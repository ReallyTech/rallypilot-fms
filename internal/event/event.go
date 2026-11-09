// Package event stores what an event is made of: settings, teams and matches.
// A data directory holds one event, so nothing here is keyed by event.
package event

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/schedule"
)

// ErrInvalid marks input that can never be accepted.
var ErrInvalid = errors.New("invalid input")

// ErrConflict marks a change the event's current state does not allow.
var ErrConflict = errors.New("conflict")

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
	EventKey         string `json:"eventKey"`
	Name             string `json:"name"`
	EnergizedGoal    int    `json:"energizedGoal"`
	SuperchargedGoal int    `json:"superchargedGoal"`
	TraversalGoal    int    `json:"traversalGoal"`
}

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

// Alliance is a playoff alliance. Picks start with the captain.
type Alliance struct {
	Seed   int   `json:"seed"`
	Picks  []int `json:"picks"`
	Backup int   `json:"backup,omitempty"`
}

// Award is an event award.
type Award struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Team   int    `json:"team,omitempty"`
	Person string `json:"person,omitempty"`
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
	err := q.QueryRowContext(ctx, `SELECT event_key, name, energized_goal, supercharged_goal, traversal_goal
		FROM event_settings WHERE id = 1`).
		Scan(&s.EventKey, &s.Name, &s.EnergizedGoal, &s.SuperchargedGoal, &s.TraversalGoal)
	return s, err
}

// Settings returns the event settings.
func (s *Store) Settings(ctx context.Context) (Settings, error) {
	return GetSettings(ctx, s.db)
}

// SaveSettings replaces the event settings.
func (s *Store) SaveSettings(ctx context.Context, settings Settings) error {
	if settings.EnergizedGoal < 0 || settings.SuperchargedGoal < 0 || settings.TraversalGoal < 0 {
		return fmt.Errorf("%w: goals must not be negative", ErrInvalid)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE event_settings SET event_key = ?, name = ?, energized_goal = ?,
		supercharged_goal = ?, traversal_goal = ? WHERE id = 1`,
		strings.TrimSpace(settings.EventKey), strings.TrimSpace(settings.Name),
		settings.EnergizedGoal, settings.SuperchargedGoal, settings.TraversalGoal)
	return err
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
	return tx.Commit()
}

// DeleteTeam removes a team that no schedule refers to.
func (s *Store) DeleteTeam(ctx context.Context, number int) error {
	var scheduled int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM matches`).Scan(&scheduled); err != nil {
		return err
	}
	if scheduled > 0 {
		return fmt.Errorf("%w: cannot remove a team once a schedule exists", ErrConflict)
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM teams WHERE number = ?`, number)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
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
	generated, err := schedule.Generate(ctx, schedule.Options{
		Teams: numbers, MatchesPerTeam: request.MatchesPerTeam, Seed: request.Seed,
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
	if err := schedule.Validate(matches, numbers, matchesPerTeam); err != nil {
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
	return tx.Commit()
}

// ListAlliances returns alliances ordered by seed.
func ListAlliances(ctx context.Context, q Querier) ([]Alliance, error) {
	rows, err := q.QueryContext(ctx, `SELECT seed, picks, backup FROM alliances ORDER BY seed`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	alliances := []Alliance{}
	for rows.Next() {
		var a Alliance
		var picks string
		if err := rows.Scan(&a.Seed, &picks, &a.Backup); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(picks), &a.Picks); err != nil {
			return nil, fmt.Errorf("alliance %d: %w", a.Seed, err)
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
	rows, err := s.db.QueryContext(ctx, `SELECT award_key, name, team, person FROM awards ORDER BY award_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	awards := []Award{}
	for rows.Next() {
		var a Award
		if err := rows.Scan(&a.Key, &a.Name, &a.Team, &a.Person); err != nil {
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO awards (award_key, name, team, person) VALUES (?, ?, ?, ?)`,
			a.Key, a.Name, a.Team, a.Person); err != nil {
			return err
		}
	}
	return tx.Commit()
}
