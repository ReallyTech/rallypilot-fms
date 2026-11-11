// Package event stores what an event is made of: settings, teams and matches.
// A data directory holds one event, so nothing here is keyed by event.
package event

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/schedule"
	"github.com/penguin04172/rallypilot-fms/internal/season/games"
)

// ErrInvalid marks input that can never be accepted.
var ErrInvalid = errors.New("invalid input")

// ErrConflict marks a change the event's current state does not allow.
var ErrConflict = errors.New("conflict")

// ErrBackupConfirmation marks a lineup naming a team outside the alliance. Confirming
// makes that team a permanent member, so a typing mistake must not do it silently.
var ErrBackupConfirmation = errors.New("backup team needs confirmation")

// ErrNotFound marks a missing record.
var ErrNotFound = errors.New("not found")

// Querier is satisfied by *sql.DB and *sql.Tx, so results can reuse these reads
// inside its transactions.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Settings are the event-wide options.
type Settings struct {
	EventKey string `json:"eventKey"`
	Name     string `json:"name"`
	// SeasonID is changed only through SelectSeason, which also resets what depends
	// on it. Saving settings with another ID is refused.
	SeasonID      string          `json:"seasonId"`
	SeasonOptions json.RawMessage `json:"seasonOptions"`
	// PhaseSeconds overrides the game's phase lengths; zero removes a phase. It
	// takes effect when the next match loads.
	PhaseSeconds     map[string]int `json:"phaseSeconds"`
	MinorFoulPoints  int            `json:"minorFoulPoints"`
	MajorFoulPoints  int            `json:"majorFoulPoints"`
	UseRuleModule    bool           `json:"useRuleModule"`
	TeamsPerAlliance int            `json:"teamsPerAlliance"`
	// UseDriverStations false means robots run off their own control: every
	// station is bypassed on load and the field network is left alone.
	UseDriverStations bool `json:"useDriverStations"`
	// BackupLimit is how many backup teams an alliance may bring in.
	BackupLimit int `json:"backupLimit"`
	// RedOnLeft is true when the red alliance is on the left as seen from the
	// scoring table. Match control, the field monitor and displays follow it.
	RedOnLeft bool `json:"redOnLeft"`
	// NumAlliances and PlayoffFormat shape alliance selection and the 聯盟賽
	// bracket. Both lock once alliance selection starts.
	NumAlliances  int    `json:"numAlliances"`
	PlayoffFormat string `json:"playoffFormat"`
	// DownloadTeamInfo fills in team details from The Blue Alliance when teams
	// are added, using the TBA read key from the upload settings.
	DownloadTeamInfo bool `json:"downloadTeamInfo"`
}

// Playoff formats an event can choose; the playoff package builds each.
const (
	PlayoffSingleElimination = "single_elimination"
	PlayoffDoubleElimination = "double_elimination"
)

const (
	minAlliances = 2
	maxAlliances = 8
)

const (
	maxTeamsPerAlliance = 3
	maxPhaseSeconds     = 3600
)

// Team is a participating team.
type Team struct {
	Number     int    `json:"number"`
	Name       string `json:"name"`
	Nickname   string `json:"nickname,omitempty"`
	SchoolName string `json:"schoolName,omitempty"`
	City       string `json:"city,omitempty"`
	StateProv  string `json:"stateProv,omitempty"`
	Country    string `json:"country,omitempty"`
	RobotName  string `json:"robotName,omitempty"`
	RookieYear int    `json:"rookieYear,omitempty"`
}

// Match is a scheduled match.
type Match struct {
	Key           string                  `json:"key"`
	Type          field.MatchType         `json:"type"`
	Number        int                     `json:"number"`
	Label         string                  `json:"label"`
	ScheduledTime int64                   `json:"scheduledTime,omitempty"`
	Teams         [field.NumStations]int  `json:"teams"`
	Surrogates    [field.NumStations]bool `json:"surrogates"`
	SetKey        string                  `json:"setKey,omitempty"`
	SetMatch      int                     `json:"setMatch,omitempty"`
	RedSeed       int                     `json:"redSeed,omitempty"`
	BlueSeed      int                     `json:"blueSeed,omitempty"`
	Hidden        bool                    `json:"hidden,omitempty"`
	Winner        string                  `json:"winner,omitempty"`
	TiebreakCause string                  `json:"tiebreakReason,omitempty"`
}

// Complete reports whether the match has an official result.
func (m Match) Complete() bool {
	return m.Winner != ""
}

// Alliance is a playoff alliance. Picks start with the captain. A backup team stays
// a member once called, so the team it replaced can also return.
type Alliance struct {
	Seed    int   `json:"seed"`
	Picks   []int `json:"picks"`
	Backups []int `json:"backups"`
}

// Members returns everyone on the alliance.
func (a Alliance) Members() []int {
	return append(slices.Clone(a.Picks), a.Backups...)
}

// Award is an event award. Winners are entered before the ceremony, so an award
// stays private until Published; revealing it on the awards screen publishes it.
type Award struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Team      int    `json:"team,omitempty"`
	Person    string `json:"person,omitempty"`
	Published bool   `json:"published"`
}

// WithoutWinner returns the award with its winner removed, for the public before
// it is published.
func (a Award) WithoutWinner() Award {
	a.Team, a.Person = 0, ""
	return a
}

// Store reads and writes event records.
type Store struct {
	db *sql.DB
}

// NewStore returns a Store on db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// GetSettings returns the event settings.
func GetSettings(ctx context.Context, q Querier) (Settings, error) {
	var s Settings
	var options, phases string
	err := q.QueryRowContext(ctx, `SELECT event_key, name, season_id, season_options, phase_seconds,
		minor_foul_points, major_foul_points, use_rule_module, teams_per_alliance, use_driver_stations, backup_limit,
		red_on_left, num_alliances, playoff_format, download_team_info FROM event_settings WHERE id = 1`).
		Scan(&s.EventKey, &s.Name, &s.SeasonID, &options, &phases, &s.MinorFoulPoints, &s.MajorFoulPoints,
			&s.UseRuleModule, &s.TeamsPerAlliance, &s.UseDriverStations, &s.BackupLimit, &s.RedOnLeft,
			&s.NumAlliances, &s.PlayoffFormat, &s.DownloadTeamInfo)
	if err != nil {
		return Settings{}, err
	}
	s.SeasonOptions = json.RawMessage(options)
	if err := json.Unmarshal([]byte(phases), &s.PhaseSeconds); err != nil {
		return Settings{}, fmt.Errorf("phase seconds: %w", err)
	}
	return s, nil
}

// Settings returns the event settings.
func (s *Store) Settings(ctx context.Context) (Settings, error) {
	return GetSettings(ctx, s.db)
}

// SaveSettings replaces the event settings. What scores already depend on is
// locked once a result exists, and the team count once a schedule exists.
func (s *Store) SaveSettings(ctx context.Context, settings Settings) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := GetSettings(ctx, tx)
	if err != nil {
		return err
	}
	if settings.SeasonID == "" {
		settings.SeasonID = current.SeasonID
	}
	if settings.SeasonID != current.SeasonID {
		return fmt.Errorf("%w: 更換賽季請使用選擇賽季功能", ErrConflict)
	}
	if len(settings.SeasonOptions) == 0 {
		settings.SeasonOptions = current.SeasonOptions
	}
	if settings.PhaseSeconds == nil {
		settings.PhaseSeconds = map[string]int{}
	}
	// A client that predates these settings leaves them as they are.
	if settings.NumAlliances == 0 {
		settings.NumAlliances = current.NumAlliances
	}
	if settings.PlayoffFormat == "" {
		settings.PlayoffFormat = current.PlayoffFormat
	}
	if err := checkSettings(settings); err != nil {
		return err
	}
	results, matches, err := eventProgress(ctx, tx)
	if err != nil {
		return err
	}
	if matches > 0 && settings.TeamsPerAlliance != current.TeamsPerAlliance {
		return fmt.Errorf("%w: 已有賽程，不能變更每聯盟隊數", ErrConflict)
	}
	if settings.NumAlliances != current.NumAlliances || settings.PlayoffFormat != current.PlayoffFormat {
		selectionStarted, err := allianceSelectionStarted(ctx, tx)
		if err != nil {
			return err
		}
		if selectionStarted {
			return fmt.Errorf("%w: 聯盟選擇已開始，不能變更聯盟數或聯盟賽賽制", ErrConflict)
		}
	}
	if results > 0 && (settings.MinorFoulPoints != current.MinorFoulPoints ||
		settings.MajorFoulPoints != current.MajorFoulPoints ||
		settings.UseRuleModule != current.UseRuleModule ||
		!sameJSON(settings.SeasonOptions, current.SeasonOptions)) {
		return fmt.Errorf("%w: 已有比賽成績，不能變更計分設定", ErrConflict)
	}
	phases, err := json.Marshal(settings.PhaseSeconds)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE event_settings SET event_key = ?, name = ?, season_options = ?,
		phase_seconds = ?, minor_foul_points = ?, major_foul_points = ?, use_rule_module = ?, teams_per_alliance = ?,
		use_driver_stations = ?, backup_limit = ?, red_on_left = ?, num_alliances = ?, playoff_format = ?,
		download_team_info = ? WHERE id = 1`,
		strings.TrimSpace(settings.EventKey), strings.TrimSpace(settings.Name), string(settings.SeasonOptions),
		string(phases), settings.MinorFoulPoints, settings.MajorFoulPoints, settings.UseRuleModule,
		settings.TeamsPerAlliance, settings.UseDriverStations, settings.BackupLimit, settings.RedOnLeft,
		settings.NumAlliances, settings.PlayoffFormat, settings.DownloadTeamInfo); err != nil {
		return err
	}
	return tx.Commit()
}

func checkSettings(settings Settings) error {
	game, ok := games.Lookup(settings.SeasonID)
	if !ok {
		return fmt.Errorf("%w: unknown season %q", ErrInvalid, settings.SeasonID)
	}
	if err := game.CheckOptions(settings.SeasonOptions); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	for name, seconds := range settings.PhaseSeconds {
		if seconds < 0 || seconds > maxPhaseSeconds {
			return fmt.Errorf("%w: phase %s must be 0 to %d seconds", ErrInvalid, name, maxPhaseSeconds)
		}
	}
	if err := game.CheckTimeline(game.DefaultTimeline().WithSeconds(settings.PhaseSeconds)); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if settings.MinorFoulPoints < 0 || settings.MajorFoulPoints < 0 {
		return fmt.Errorf("%w: foul points must not be negative", ErrInvalid)
	}
	if settings.TeamsPerAlliance < 1 || settings.TeamsPerAlliance > maxTeamsPerAlliance {
		return fmt.Errorf("%w: teams per alliance must be 1 to %d", ErrInvalid, maxTeamsPerAlliance)
	}
	if settings.BackupLimit < 0 {
		return fmt.Errorf("%w: backup limit must not be negative", ErrInvalid)
	}
	if settings.NumAlliances < minAlliances || settings.NumAlliances > maxAlliances {
		return fmt.Errorf("%w: alliance count must be %d to %d", ErrInvalid, minAlliances, maxAlliances)
	}
	if settings.PlayoffFormat != PlayoffSingleElimination && settings.PlayoffFormat != PlayoffDoubleElimination {
		return fmt.Errorf("%w: unknown playoff format %q", ErrInvalid, settings.PlayoffFormat)
	}
	return nil
}

// allianceSelectionStarted reports whether alliances are being or have been chosen.
func allianceSelectionStarted(ctx context.Context, q Querier) (bool, error) {
	var count int
	err := q.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM alliance_selection) + (SELECT COUNT(*) FROM alliances)`).
		Scan(&count)
	return count > 0, err
}

func sameJSON(left, right json.RawMessage) bool {
	var leftValue, rightValue any
	if json.Unmarshal(left, &leftValue) != nil || json.Unmarshal(right, &rightValue) != nil {
		return false
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func eventProgress(ctx context.Context, q Querier) (results, matches int, err error) {
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM match_results`).Scan(&results); err != nil {
		return 0, 0, err
	}
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM matches`).Scan(&matches); err != nil {
		return 0, 0, err
	}
	return results, matches, nil
}

// SelectSeason changes the event's game and resets the settings that belong to
// the old one. It is refused once any result exists.
func (s *Store) SelectSeason(ctx context.Context, id string) (Settings, error) {
	game, ok := games.Lookup(id)
	if !ok {
		return Settings{}, fmt.Errorf("%w: unknown season %q", ErrInvalid, id)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()
	results, _, err := eventProgress(ctx, tx)
	if err != nil {
		return Settings{}, err
	}
	if results > 0 {
		return Settings{}, fmt.Errorf("%w: 已有比賽成績，不能更換賽季", ErrConflict)
	}
	info := game.Info()
	if _, err := tx.ExecContext(ctx, `UPDATE event_settings SET season_id = ?, season_options = ?, phase_seconds = '{}',
		minor_foul_points = ?, major_foul_points = ? WHERE id = 1`,
		id, string(game.DefaultOptions()), info.DefaultMinorFoulPoints, info.DefaultMajorFoulPoints); err != nil {
		return Settings{}, err
	}
	if err := tx.Commit(); err != nil {
		return Settings{}, err
	}
	return s.Settings(ctx)
}

// ListTeams returns all teams ordered by number.
func ListTeams(ctx context.Context, q Querier) ([]Team, error) {
	rows, err := q.QueryContext(ctx, `SELECT number, name, nickname, school_name, city, state_prov, country,
		robot_name, rookie_year FROM teams ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	teams := []Team{}
	for rows.Next() {
		var t Team
		if err := rows.Scan(&t.Number, &t.Name, &t.Nickname, &t.SchoolName, &t.City, &t.StateProv, &t.Country,
			&t.RobotName, &t.RookieYear); err != nil {
			return nil, err
		}
		teams = append(teams, t)
	}
	return teams, rows.Err()
}

// Teams returns all teams ordered by number.
func (s *Store) Teams(ctx context.Context) ([]Team, error) {
	return ListTeams(ctx, s.db)
}

// SaveTeams inserts or updates teams atomically.
func (s *Store) SaveTeams(ctx context.Context, teams []Team) error {
	return s.SaveTeamsWithKeys(ctx, teams, nil)
}

// SaveTeamsWithKeys saves teams and sets the WPA keys given for some of them. A
// team that still has no key gets a new one.
func (s *Store) SaveTeamsWithKeys(ctx context.Context, teams []Team, wpaKeys map[int]string) error {
	for number, key := range wpaKeys {
		if err := CheckWPAKey(key); err != nil {
			return fmt.Errorf("隊伍 %d：%w", number, err)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range teams {
		if t.Number < 1 || t.Number > field.MaxTeamNumber {
			return fmt.Errorf("%w: team %d out of range", ErrInvalid, t.Number)
		}
		name := strings.TrimSpace(t.Name)
		if name == "" {
			name = fmt.Sprintf("Team %d", t.Number)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO teams (number, name, nickname, school_name, city, state_prov,
			country, robot_name, rookie_year) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (number) DO UPDATE SET name = excluded.name, nickname = excluded.nickname,
			school_name = excluded.school_name, city = excluded.city, state_prov = excluded.state_prov,
			country = excluded.country, robot_name = excluded.robot_name, rookie_year = excluded.rookie_year`,
			t.Number, name, t.Nickname, t.SchoolName, t.City, t.StateProv, t.Country, t.RobotName, t.RookieYear); err != nil {
			return err
		}
	}
	for number, key := range wpaKeys {
		if _, err := tx.ExecContext(ctx, `UPDATE teams SET wpa_key = ? WHERE number = ?`, key, number); err != nil {
			return err
		}
	}
	if err := fillMissingWPAKeys(ctx, tx); err != nil {
		return err
	}
	if err := MarkChanged(ctx, tx, time.Now(), "", SectionTeams); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteTeam removes a team that no schedule refers to.
func (s *Store) DeleteTeam(ctx context.Context, number int) error {
	var scheduled int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM matches`).Scan(&scheduled); err != nil {
		return err
	}
	if scheduled > 0 {
		return fmt.Errorf("%w: 已有賽程，不能移除隊伍", ErrConflict)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM teams WHERE number = ?`, number)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	if err := MarkChanged(ctx, tx, time.Now(), "", SectionTeams); err != nil {
		return err
	}
	return tx.Commit()
}

const matchColumns = `match_key, match_type, number, label, scheduled_time, teams, surrogates,
	set_key, set_match, red_seed, blue_seed, hidden, winner, tiebreak_reason`

func scanMatch(scan func(...any) error) (Match, error) {
	var m Match
	var teams, surrogates string
	if err := scan(&m.Key, &m.Type, &m.Number, &m.Label, &m.ScheduledTime, &teams, &surrogates,
		&m.SetKey, &m.SetMatch, &m.RedSeed, &m.BlueSeed, &m.Hidden, &m.Winner, &m.TiebreakCause); err != nil {
		return Match{}, err
	}
	if err := json.Unmarshal([]byte(teams), &m.Teams); err != nil {
		return Match{}, fmt.Errorf("match %s teams: %w", m.Key, err)
	}
	if err := json.Unmarshal([]byte(surrogates), &m.Surrogates); err != nil {
		return Match{}, fmt.Errorf("match %s surrogates: %w", m.Key, err)
	}
	return m, nil
}

// GetMatch returns one match by key.
func GetMatch(ctx context.Context, q Querier, key string) (Match, error) {
	m, err := scanMatch(q.QueryRowContext(ctx,
		`SELECT `+matchColumns+` FROM matches WHERE match_key = ?`, key).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Match{}, ErrNotFound
	}
	return m, err
}

// ListMatches returns matches of one type in play order, or all when t is empty.
func ListMatches(ctx context.Context, q Querier, t field.MatchType) ([]Match, error) {
	query := `SELECT ` + matchColumns + ` FROM matches`
	args := []any{}
	if t != "" {
		query += ` WHERE match_type = ?`
		args = append(args, t)
	}
	query += ` ORDER BY CASE match_type WHEN 'practice' THEN 0 WHEN 'qualification' THEN 1 ELSE 2 END, number`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := []Match{}
	for rows.Next() {
		m, err := scanMatch(rows.Scan)
		if err != nil {
			return nil, err
		}
		matches = append(matches, m)
	}
	return matches, rows.Err()
}

// Matches returns matches of one type, or all when t is empty.
func (s *Store) Matches(ctx context.Context, t field.MatchType) ([]Match, error) {
	return ListMatches(ctx, s.db, t)
}

// ScheduleRequest describes a schedule to generate.
type ScheduleRequest struct {
	Type           field.MatchType  `json:"type"`
	MatchesPerTeam int              `json:"matchesPerTeam"`
	Seed           int64            `json:"seed"`
	Blocks         []ScheduleWindow `json:"blocks"`
}

// ScheduleWindow is a run of evenly spaced matches.
type ScheduleWindow struct {
	Start       time.Time `json:"start"`
	NumMatches  int       `json:"numMatches"`
	SpacingSecs int       `json:"spacingSecs"`
}

// Blocks converts windows to the scheduler's form.
func (r ScheduleRequest) blocks() []schedule.Block {
	blocks := make([]schedule.Block, len(r.Blocks))
	for i, w := range r.Blocks {
		blocks[i] = schedule.Block{
			Start:      w.Start,
			NumMatches: w.NumMatches,
			Spacing:    time.Duration(w.SpacingSecs) * time.Second,
		}
	}
	return blocks
}

// GenerateSchedule builds and stores a schedule from the event's teams.
func (s *Store) GenerateSchedule(ctx context.Context, request ScheduleRequest) ([]Match, error) {
	if request.Type != field.MatchPractice && request.Type != field.MatchQualification {
		return nil, fmt.Errorf("%w: only practice and qualification schedules are generated", ErrInvalid)
	}
	teams, err := s.Teams(ctx)
	if err != nil {
		return nil, err
	}
	numbers := make([]int, len(teams))
	for i, team := range teams {
		numbers[i] = team.Number
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	generated, err := schedule.Generate(ctx, schedule.Options{
		Teams: numbers, MatchesPerTeam: request.MatchesPerTeam, Seed: request.Seed,
		TeamsPerAlliance: settings.TeamsPerAlliance,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := s.storeSchedule(ctx, request.Type, generated, request.blocks()); err != nil {
		return nil, err
	}
	return s.Matches(ctx, request.Type)
}

// ImportSchedule validates and stores an externally made schedule.
func (s *Store) ImportSchedule(ctx context.Context, t field.MatchType, matchesPerTeam int, matches []schedule.Match, windows []ScheduleWindow) ([]Match, error) {
	if t != field.MatchPractice && t != field.MatchQualification {
		return nil, fmt.Errorf("%w: only practice and qualification schedules are imported", ErrInvalid)
	}
	teams, err := s.Teams(ctx)
	if err != nil {
		return nil, err
	}
	numbers := make([]int, len(teams))
	for i, team := range teams {
		numbers[i] = team.Number
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if err := schedule.Validate(matches, numbers, matchesPerTeam, settings.TeamsPerAlliance); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	request := ScheduleRequest{Blocks: windows}
	if err := s.storeSchedule(ctx, t, matches, request.blocks()); err != nil {
		return nil, err
	}
	return s.Matches(ctx, t)
}

func matchKeyFor(t field.MatchType, number int) (key, label string) {
	if t == field.MatchPractice {
		return fmt.Sprintf("pm%d", number), fmt.Sprintf("練習 %d", number)
	}
	return fmt.Sprintf("qm%d", number), fmt.Sprintf("資格 %d", number)
}

func (s *Store) storeSchedule(ctx context.Context, t field.MatchType, matches []schedule.Match, blocks []schedule.Block) error {
	var times []time.Time
	if len(blocks) > 0 {
		var err error
		if times, err = schedule.AssignTimes(len(matches), blocks); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Results reference matches, so a played schedule can never be replaced.
	var played int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM match_results r JOIN matches m
		ON m.match_key = r.match_key WHERE m.match_type = ?`, t).Scan(&played); err != nil {
		return err
	}
	if played > 0 {
		return fmt.Errorf("%w: this schedule already has results", ErrConflict)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM matches WHERE match_type = ?`, t); err != nil {
		return err
	}
	for i, match := range matches {
		key, label := matchKeyFor(t, match.Number)
		teams, err := json.Marshal([field.NumStations]int{
			match.Red[0], match.Red[1], match.Red[2], match.Blue[0], match.Blue[1], match.Blue[2],
		})
		if err != nil {
			return err
		}
		surrogates, err := json.Marshal([field.NumStations]bool{
			match.RedSurrogate[0], match.RedSurrogate[1], match.RedSurrogate[2],
			match.BlueSurrogate[0], match.BlueSurrogate[1], match.BlueSurrogate[2],
		})
		if err != nil {
			return err
		}
		var at int64
		if times != nil {
			at = times[i].Unix()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO matches (match_key, match_type, number, label,
			scheduled_time, teams, surrogates) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			key, t, match.Number, label, at, string(teams), string(surrogates)); err != nil {
			return err
		}
	}
	// Gaps between the time blocks, such as lunch, become the level's planned breaks.
	if err := ReplacePlannedBreaks(ctx, tx, t, blockGapBreaks(t, matches, blocks)); err != nil {
		return err
	}
	// Practice matches are never published.
	if t != field.MatchPractice {
		if err := MarkChanged(ctx, tx, time.Now(), "", SectionMatches); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListAlliances returns alliances ordered by seed.
func ListAlliances(ctx context.Context, q Querier) ([]Alliance, error) {
	rows, err := q.QueryContext(ctx, `SELECT seed, picks, backups FROM alliances ORDER BY seed`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	alliances := []Alliance{}
	for rows.Next() {
		var a Alliance
		var picks, backups string
		if err := rows.Scan(&a.Seed, &picks, &backups); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(picks), &a.Picks); err != nil {
			return nil, fmt.Errorf("alliance %d: %w", a.Seed, err)
		}
		if err := json.Unmarshal([]byte(backups), &a.Backups); err != nil {
			return nil, fmt.Errorf("alliance %d backups: %w", a.Seed, err)
		}
		alliances = append(alliances, a)
	}
	return alliances, rows.Err()
}

// Alliances returns alliances ordered by seed.
func (s *Store) Alliances(ctx context.Context) ([]Alliance, error) {
	return ListAlliances(ctx, s.db)
}

// ListAwards returns awards ordered by key.
func (s *Store) ListAwards(ctx context.Context) ([]Award, error) {
	return ListAwards(ctx, s.db)
}

// ListAwards returns awards ordered by key.
func ListAwards(ctx context.Context, q Querier) ([]Award, error) {
	rows, err := q.QueryContext(ctx, `SELECT award_key, name, team, person, published FROM awards ORDER BY award_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	awards := []Award{}
	for rows.Next() {
		var a Award
		if err := rows.Scan(&a.Key, &a.Name, &a.Team, &a.Person, &a.Published); err != nil {
			return nil, err
		}
		awards = append(awards, a)
	}
	return awards, rows.Err()
}

// SaveAwards replaces every award atomically.
func (s *Store) SaveAwards(ctx context.Context, awards []Award) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM awards`); err != nil {
		return err
	}
	for _, a := range awards {
		if strings.TrimSpace(a.Key) == "" || strings.TrimSpace(a.Name) == "" {
			return fmt.Errorf("%w: an award needs a key and a name", ErrInvalid)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO awards (award_key, name, team, person, published)
			VALUES (?, ?, ?, ?, ?)`, a.Key, a.Name, a.Team, a.Person, a.Published); err != nil {
			return err
		}
	}
	if err := MarkChanged(ctx, tx, time.Now(), "", SectionAwards); err != nil {
		return err
	}
	return tx.Commit()
}

// PublishAward makes an award's winner public. Publishing an award twice is fine.
func (s *Store) PublishAward(ctx context.Context, key string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE awards SET published = 1 WHERE award_key = ? AND published = 0`, key)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return err
	} else if changed == 0 {
		return nil
	}
	if err := MarkChanged(ctx, tx, time.Now(), "", SectionAwards); err != nil {
		return err
	}
	return tx.Commit()
}
