// Package tba publishes the event to The Blue Alliance through its trusted write
// API, signed with the event's Auth ID and Secret.
package tba

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
)

// defaultBaseURL is The Blue Alliance; tests and the simulator replace it.
const defaultBaseURL = "https://www.thebluealliance.com"

// maxErrorBody is how much of an error response reaches the operator.
const maxErrorBody = 300

type client struct {
	base     string
	http     *http.Client
	settings publish.TBASettings
}

// New returns a Target for the current settings. An empty baseURL means TBA itself.
func New(baseURL string, httpClient *http.Client) publish.NewTarget {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return func(settings publish.Settings) publish.Target {
		return &client{strings.TrimRight(baseURL, "/"), httpClient, settings.TBA}
	}
}

// keys turns team numbers into TBA team keys such as frc254.
func keys(numbers []int) []string {
	result := make([]string, 0, len(numbers))
	for _, number := range numbers {
		result = append(result, fmt.Sprintf("frc%d", number))
	}
	return result
}

// request sends one request. Writes are signed with the MD5 of the secret, the
// path and the body; reads carry the read key.
func (client *client) request(ctx context.Context, method, path string, value any) ([]byte, error) {
	var body []byte
	var err error
	if value != nil {
		body, err = json.Marshal(value)
		if err != nil {
			return nil, err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, client.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "RallyPilot-FMS")
	if method == http.MethodPost {
		signature := md5.Sum(append([]byte(client.settings.AuthSecret+path), body...))
		request.Header.Set("X-TBA-Auth-Id", client.settings.AuthID)
		request.Header.Set("X-TBA-Auth-Sig", fmt.Sprintf("%x", signature))
		request.Header.Set("Content-Type", "application/json")
	} else {
		request.Header.Set("X-TBA-Auth-Key", client.settings.ReadKey)
	}
	response, err := client.http.Do(request)
	if err != nil {
		return nil, messages.WrapCause(nil, err, "tba.connect_failed")
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode == 200 {
		return data, nil
	}
	if response.StatusCode == 401 || response.StatusCode == 403 {
		return nil, publish.Stop(messages.Wrap(nil, "tba.auth_rejected", "status", response.StatusCode))
	}
	if len(data) > maxErrorBody {
		data = data[:maxErrorBody]
	}
	message := string(data)
	// TBA might echo credentials back; they must never reach a screen or a log.
	credentials := []string{
		client.settings.AuthSecret, client.settings.ReadKey, client.settings.AuthID,
		request.Header.Get("X-TBA-Auth-Sig"),
	}
	for _, secret := range credentials {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, messages.New("tba.hidden").String())
		}
	}
	err = messages.Wrap(nil, "tba.reply_error", "status", response.StatusCode, "reply", message)
	if response.StatusCode >= 400 && response.StatusCode < 500 {
		err = publish.Stop(err)
	}
	return nil, err
}

// matchKey splits a key such as qm12 or sf7m1 into level, set and match.
var matchKey = regexp.MustCompile(`^(qm|ef|qf|sf|f)([0-9]+)(?:m([0-9]+))?$`)

// Publish sends only the sections that changed, in a fixed order, and stops at
// the first failure. It remembers the match keys it sent, so keys withdrawn from
// the schedule can be deleted on TBA.
func (client *client) Publish(ctx context.Context, doc publish.Document, attempt publish.Attempt) (publish.Outcome, error) {
	outcome := publish.Outcome{Revision: max(time.Now().UnixMilli(), attempt.LastRevision+1)}
	send := func(action string, body any) error {
		_, err := client.request(ctx, "POST", "/api/trusted/v1/event/"+strings.ToLower(client.settings.EventCode)+"/"+action, body)
		return err
	}
	if attempt.Changes.Has(event.SectionTeams) {
		numbers := []int{}
		for _, team := range doc.Content.Teams {
			numbers = append(numbers, team.Number)
		}
		if err := send("team_list/update", keys(numbers)); err != nil {
			return outcome, err
		}
	}
	if attempt.Changes.Has(event.SectionMatches) {
		memory := struct {
			MatchKeys []string `json:"matchKeys"`
		}{MatchKeys: []string{}}
		if len(attempt.Memory) > 0 {
			if err := json.Unmarshal(attempt.Memory, &memory); err != nil {
				return outcome, publish.Stop(messages.Wrap(nil, "tba.invalid_match_record"))
			}
		}
		matches := []any{}
		current := []string{}
		for _, match := range doc.Content.Matches {
			parts := matchKey.FindStringSubmatch(match.Key)
			if parts == nil {
				return outcome, publish.Stop(messages.Wrap(nil, "tba.invalid_match_key", "match", match.Key))
			}
			first, _ := strconv.Atoi(parts[2])
			set, number := 1, first
			if parts[3] != "" {
				set = first
				number, _ = strconv.Atoi(parts[3])
			}
			alliance := func(side publish.MatchAlliance) any {
				return map[string]any{
					"teams":      keys(side.Teams),
					"surrogates": keys(side.Surrogates),
					"dqs":        keys(side.DQs),
					"score":      side.Score,
				}
			}
			var breakdown *publish.Breakdown
			if match.Status == publish.StatusCompleted {
				breakdown = match.ScoreBreakdown
			}
			body := map[string]any{
				"comp_level":   parts[1],
				"set_number":   set,
				"match_number": number,
				"alliances": map[string]any{
					"red":  alliance(match.Alliances.Red),
					"blue": alliance(match.Alliances.Blue),
				},
				"score_breakdown": breakdown,
			}
			if !match.ScheduledAt.IsZero() {
				body["time_string"] = match.ScheduledAt.Format("3:04 PM")
				body["time_utc"] = match.ScheduledAt.UTC().Format("2006-01-02T15:04:05")
			}
			matches = append(matches, body)
			current = append(current, match.Key)
		}
		if err := send("matches/update", matches); err != nil {
			return outcome, err
		}
		removed := []string{}
		for _, key := range memory.MatchKeys {
			if !slices.Contains(current, key) {
				removed = append(removed, key)
			}
		}
		if len(removed) > 0 {
			if err := send("matches/delete", removed); err != nil {
				return outcome, err
			}
		}
		memory.MatchKeys = current
		outcome.Memory, _ = json.Marshal(memory)
	}
	if attempt.Changes.Has(event.SectionRankings) && len(doc.Content.Rankings) > 0 {
		names := []string{"RP"}
		for _, column := range doc.Event.RankingColumns {
			name := column.Short
			if name == "" {
				name = column.Key
			}
			names = append(names, name)
		}
		rows := []any{}
		for _, ranking := range doc.Content.Rankings {
			row := map[string]any{
				"team_key": fmt.Sprintf("frc%d", ranking.Team),
				"rank":     ranking.Rank,
				"wins":     ranking.Wins,
				"losses":   ranking.Losses,
				"ties":     ranking.Ties,
				"dqs":      ranking.DQs,
				"played":   ranking.Played,
				"RP":       roundToHundredths(ranking.RankingScore),
			}
			for index, column := range doc.Event.RankingColumns {
				row[names[index+1]] = roundToHundredths(ranking.Values[column.Key])
			}
			rows = append(rows, row)
		}
		if err := send("rankings/update", map[string]any{"breakdowns": names, "rankings": rows}); err != nil {
			return outcome, err
		}
	}
	if attempt.Changes.Has(event.SectionAlliances) {
		alliances := slices.Clone(doc.Content.Alliances)
		slices.SortFunc(alliances, func(left, right publish.Alliance) int { return left.Seed - right.Seed })
		rows := [][]string{}
		for _, alliance := range alliances {
			numbers := slices.Clone(alliance.Picks)
			if alliance.Backup != 0 {
				numbers = append(numbers, alliance.Backup)
			}
			rows = append(rows, keys(numbers))
		}
		if len(rows) > 0 {
			if err := send("alliance_selections/update", rows); err != nil {
				return outcome, err
			}
		}
		if doc.Event.TBAPlayoffType != nil {
			if err := send("info/update", map[string]any{"playoff_type": *doc.Event.TBAPlayoffType}); err != nil {
				return outcome, err
			}
		}
	}
	if attempt.Changes.Has(event.SectionAwards) {
		rows := []any{}
		for _, award := range doc.Content.Awards {
			var team, person any
			if award.Team != 0 {
				team = fmt.Sprintf("frc%d", award.Team)
			}
			if award.Person != "" {
				person = award.Person
			}
			rows = append(rows, map[string]any{"name_str": award.Name, "team_key": team, "awardee": person})
		}
		if err := send("awards/update", rows); err != nil {
			return outcome, err
		}
	}
	return outcome, nil
}

func roundToHundredths(value float64) float64 {
	return math.Round(value*100) / 100
}

// Test confirms the event exists through the read API. TBA has no dry run, so the
// write credentials are only checked by the first real upload.
func (client *client) Test(ctx context.Context, doc publish.Document) (string, error) {
	if client.settings.ReadKey == "" {
		return "", messages.Wrap(nil, "tba.read_key_required")
	}
	data, err := client.request(ctx, "GET", "/api/v3/event/"+strings.ToLower(client.settings.EventCode), nil)
	if err != nil {
		return "", messages.WrapCause(nil, err, "tba.event_check_failed")
	}
	var result struct {
		Name string `json:"name"`
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return "", err
	}
	return messages.New("tba.test_ok", "name", result.Name).String(), nil
}
