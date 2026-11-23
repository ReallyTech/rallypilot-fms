// Package tbaimport fills in team details and avatars from The Blue Alliance's
// read API, using the person's own Read API key.
package tbaimport

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
)

// Limits for importing.
const (
	defaultBaseURL = "https://www.thebluealliance.com"
	// parallelRequests keeps the import polite to TBA.
	parallelRequests = 4
	maxAvatarBytes   = 64 << 10
	maxResponseBytes = 2 << 20
)

// ImportOptions choose which teams to import and whether to replace filled fields.
type ImportOptions struct {
	Teams     []int `json:"teams"`
	Overwrite bool  `json:"overwrite"`
}

// TeamImport is one team's result. Error is in Traditional Chinese.
type TeamImport struct {
	Number  int    `json:"number"`
	Updated bool   `json:"updated"`
	Avatar  bool   `json:"avatar"`
	Error   string `json:"error,omitempty"`
}

// Importer imports team details. Imports run one at a time.
type Importer struct {
	db     *sql.DB
	events *event.Store
	base   string
	http   *http.Client
	mutex  sync.Mutex
}

// New returns an Importer. An empty baseURL means TBA itself.
func New(db *sql.DB, events *event.Store, baseURL string, httpClient *http.Client) *Importer {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Importer{db: db, events: events, base: strings.TrimRight(baseURL, "/"), http: httpClient}
}

// errReadKey fails the whole import, since every request would fail the same way.
var errReadKey = messages.Wrap(nil, "tba.read_key_rejected")

func (importer *Importer) get(ctx context.Context, path, key string, value any) error {
	request, err := http.NewRequestWithContext(ctx, "GET", importer.base+"/api/v3/"+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "RallyPilot-FMS")
	request.Header.Set("X-TBA-Auth-Key", key)
	response, err := importer.http.Do(request)
	if err != nil {
		return messages.WrapCause(nil, err, "tba.connect_failed")
	}
	defer response.Body.Close()
	if response.StatusCode == 401 {
		return errReadKey
	}
	if response.StatusCode == 404 {
		return messages.Wrap(nil, "tba.not_on_tba")
	}
	if response.StatusCode != 200 {
		return messages.Wrap(nil, "tba.bad_status", "status", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(value); err != nil {
		return messages.Wrap(nil, "tba.bad_data")
	}
	return nil
}

// Import fetches each team's details, robot name and avatar, then saves every
// changed team in one call, which also marks the teams section for upload.
// Without Overwrite only empty fields are filled, and the default name
// "Team <number>" counts as empty.
func (importer *Importer) Import(ctx context.Context, options ImportOptions) ([]TeamImport, error) {
	importer.mutex.Lock()
	defer importer.mutex.Unlock()
	settings, err := publish.LoadSettings(ctx, importer.db)
	if err != nil {
		return nil, err
	}
	if settings.TBA.ReadKey == "" {
		return nil, messages.Wrap(event.ErrInvalid, "tba.read_key_missing")
	}
	configuration, err := event.GetSettings(ctx, importer.db)
	if err != nil {
		return nil, err
	}
	year := publish.SeasonYear(configuration.SeasonID)
	teams, err := importer.events.Teams(ctx)
	if err != nil {
		return nil, err
	}
	existing := map[int]event.Team{}
	for _, team := range teams {
		existing[team.Number] = team
	}
	numbers := options.Teams
	if len(numbers) == 0 {
		for _, team := range teams {
			numbers = append(numbers, team.Number)
		}
	}
	unique := []int{}
	seen := map[int]bool{}
	for _, number := range numbers {
		if !seen[number] {
			unique = append(unique, number)
			seen[number] = true
		}
	}
	numbers = unique
	reports := make([]TeamImport, len(numbers))
	changed := make([]event.Team, len(numbers))
	avatars := make([][]byte, len(numbers))
	failures := make([]error, len(numbers))
	slots := make(chan struct{}, parallelRequests)
	var workers sync.WaitGroup
	for index, number := range numbers {
		workers.Add(1)
		go func() {
			defer workers.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			report := TeamImport{Number: number}
			defer func() { reports[index] = report }()
			team, ok := existing[number]
			if !ok {
				report.Error = messages.New("tba.team_not_in_event").String()
				return
			}
			path := fmt.Sprintf("team/frc%d", number)
			var detail struct {
				Nickname, Name string
				SchoolName     string `json:"school_name"`
				City           string
				StateProv      string `json:"state_prov"`
				Country        string
				RookieYear     int `json:"rookie_year"`
			}
			var robots []struct {
				Year int
				Name string `json:"robot_name"`
			}
			var media []struct {
				Type    string
				Details struct {
					Image string `json:"base64Image"`
				}
			}
			for _, request := range []struct {
				path  string
				value any
			}{
				{path, &detail},
				{path + "/robots", &robots},
				{fmt.Sprintf("%s/media/%d", path, year), &media},
			} {
				if err := importer.get(ctx, request.path, settings.TBA.ReadKey, request.value); err != nil {
					failures[index] = err
					report.Error = err.Error()
					return
				}
			}
			if detail.Name == "" {
				detail.Name = detail.Nickname
			}
			robotName := ""
			for _, robot := range robots {
				if robot.Year == year {
					robotName = robot.Name
					break
				}
			}
			original := team
			fields := []struct {
				target *string
				value  string
			}{
				{&team.Name, detail.Name},
				{&team.Nickname, detail.Nickname},
				{&team.SchoolName, detail.SchoolName},
				{&team.City, detail.City},
				{&team.StateProv, detail.StateProv},
				{&team.Country, detail.Country},
				{&team.RobotName, robotName},
			}
			// Overwriting replaces our values with TBA's, but a field TBA leaves
			// blank, such as a robot not yet named this year, keeps ours.
			for _, field := range fields {
				if field.value == "" {
					continue
				}
				defaultName := field.target == &team.Name && team.Name == fmt.Sprintf("Team %d", number)
				empty := *field.target == "" || defaultName
				if options.Overwrite || empty {
					*field.target = field.value
				}
			}
			if detail.RookieYear > 0 && (options.Overwrite || team.RookieYear == 0) {
				team.RookieYear = detail.RookieYear
			}
			report.Updated = team != original
			changed[index] = team
			for _, item := range media {
				if item.Type != "avatar" {
					continue
				}
				data, err := base64.StdEncoding.DecodeString(item.Details.Image)
				if err != nil || len(data) >= maxAvatarBytes {
					report.Error = messages.New("tba.avatar_invalid").String()
					break
				}
				if _, err := png.Decode(bytes.NewReader(data)); err != nil {
					report.Error = messages.New("tba.avatar_not_png").String()
					break
				}
				avatars[index] = data
				break
			}
		}()
	}
	workers.Wait()
	for _, failure := range failures {
		if errors.Is(failure, errReadKey) {
			return nil, errReadKey
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	saved := []event.Team{}
	for index, report := range reports {
		if report.Updated {
			saved = append(saved, changed[index])
		}
	}
	if len(saved) > 0 {
		if err := importer.events.SaveTeams(ctx, saved); err != nil {
			return nil, err
		}
	}
	for index, data := range avatars {
		if len(data) == 0 {
			continue
		}
		_, err := importer.db.ExecContext(ctx, `INSERT INTO team_avatars (team, png, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (team) DO UPDATE SET png = excluded.png, updated_at = excluded.updated_at`,
			numbers[index], data, time.Now().Unix())
		if err != nil {
			reports[index].Error = messages.New("tba.avatar_save_failed").String()
		} else {
			reports[index].Avatar = true
		}
	}
	return reports, nil
}

// Avatar returns a team's stored avatar PNG, or event.ErrNotFound.
func (importer *Importer) Avatar(ctx context.Context, team int) ([]byte, error) {
	var data []byte
	err := importer.db.QueryRowContext(ctx, `SELECT png FROM team_avatars WHERE team=?`, team).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, event.ErrNotFound
	}
	return data, err
}
