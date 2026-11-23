package results

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
)

const maxAllianceSize = 4

func playoffStarted(ctx context.Context, q event.Querier) (bool, error) {
	var played int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM match_results r JOIN matches m ON m.match_key = r.match_key
		WHERE m.match_type = 'playoff'`).Scan(&played)
	return played > 0, err
}

// SaveAlliances replaces the alliances. Once a playoff match has been played the
// bracket depends on them, so they can no longer be replaced.
func (s *Service) SaveAlliances(ctx context.Context, alliances []event.Alliance) error {
	seen := map[int]bool{}
	for i, alliance := range alliances {
		if alliance.Seed != i+1 {
			return messages.Wrap(event.ErrInvalid, "playoff.seed_gaps")
		}
		if len(alliance.Picks) == 0 || len(alliance.Picks) > maxAllianceSize {
			return messages.Wrap(event.ErrInvalid, "playoff.alliance_size", "alliance", alliance.Seed, "max", maxAllianceSize)
		}
		for _, team := range alliance.Members() {
			if seen[team] {
				return messages.Wrap(event.ErrInvalid, "playoff.team_twice", "team", team)
			}
			seen[team] = true
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	started, err := playoffStarted(ctx, tx)
	if err != nil {
		return err
	}
	if started {
		return messages.Wrap(event.ErrConflict, "playoff.started")
	}
	known, err := event.ListTeams(ctx, tx)
	if err != nil {
		return err
	}
	numbers := make(map[int]bool, len(known))
	for _, team := range known {
		numbers[team.Number] = true
	}
	for team := range seen {
		if !numbers[team] {
			return messages.Wrap(event.ErrInvalid, "team.not_in_event", "team", team)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM alliances`); err != nil {
		return err
	}
	for _, alliance := range alliances {
		picks, err := json.Marshal(alliance.Picks)
		if err != nil {
			return err
		}
		backups := alliance.Backups
		if backups == nil {
			backups = []int{}
		}
		backupData, err := json.Marshal(backups)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO alliances (seed, picks, backups) VALUES (?, ?, ?)`,
			alliance.Seed, string(picks), string(backupData)); err != nil {
			return err
		}
	}
	// A bracket built from the previous alliances no longer applies.
	if _, err := tx.ExecContext(ctx, `DELETE FROM matches WHERE match_type = 'playoff'`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM playoff_bracket`); err != nil {
		return err
	}
	if err := event.ClearPlannedBreaks(ctx, tx, field.MatchPlayoff); err != nil {
		return err
	}
	if err := event.MarkChanged(ctx, tx, s.now(), "", event.SectionAlliances, event.SectionMatches); err != nil {
		return err
	}
	return tx.Commit()
}

// PlayoffTiming places the playoff matches in time: M1 at Start, then one every
// Interval, with each planned break pushing the matches after it back.
type PlayoffTiming struct {
	Start    time.Time
	Interval time.Duration
	Breaks   []event.PlannedBreak
}

// PlannedPlayoffMatch is one match of a bracket that is about to be generated.
type PlannedPlayoffMatch struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Round int    `json:"round"`
	Final bool   `json:"final"`
}

// Default playoff breaks, following Cheesy Arena's scheduled breaks.
const (
	fieldBreakSeconds  = 480
	awardsBreakSeconds = 900
	fieldBreakLabel    = "Field Break"
	awardsBreakLabel   = "Awards Break"
	// awardedFinals is how many finals matches get an awards break before them; the
	// overtime finals after the third match only happen if it is tied.
	awardedFinals = 3
)

// field breaks come before these rounds, giving alliances time between rounds.
var fieldBreakRounds = []int{2, 3}

type playoffMatchSpec struct {
	PlannedPlayoffMatch
	setKey   string
	setMatch int
}

// playoffMatchSpecs lists a bracket's matches in play order, with their keys.
func playoffMatchSpecs(bracket *playoff.Bracket) []playoffMatchSpec {
	var specs []playoffMatchSpec
	for _, contest := range bracket.Contests {
		for set := 1; set <= contest.MaxMatchNumber; set++ {
			label := contest.Label
			if contest.MaxMatchNumber > 1 {
				label = fmt.Sprintf("%s-%d", contest.Label, set)
			}
			specs = append(specs, playoffMatchSpec{
				PlannedPlayoffMatch: PlannedPlayoffMatch{
					Key: fmt.Sprintf("%sm%d", contest.SetKey, set), Label: label,
					Round: contest.Round, Final: contest.Lane == playoff.LaneFinal,
				},
				setKey: contest.SetKey, setMatch: set,
			})
		}
	}
	return specs
}

// PlanPlayoffs lists the matches a bracket would have and the breaks suggested
// between them, so staff can set the times before the bracket is built.
func PlanPlayoffs(format playoff.Format, numAlliances int) ([]PlannedPlayoffMatch, []event.PlannedBreak, error) {
	bracket, err := playoff.Generate(format, numAlliances)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", event.ErrInvalid, err)
	}
	matches := []PlannedPlayoffMatch{}
	breaks := []event.PlannedBreak{}
	roundsWithBreak := map[int]bool{}
	for _, spec := range playoffMatchSpecs(bracket) {
		matches = append(matches, spec.PlannedPlayoffMatch)
		switch {
		case spec.Final && spec.setMatch <= awardedFinals:
			breaks = append(breaks, event.PlannedBreak{
				MatchType: field.MatchPlayoff, BeforeMatchKey: spec.Key, Seconds: awardsBreakSeconds, Label: awardsBreakLabel,
			})
		case !spec.Final && slices.Contains(fieldBreakRounds, spec.Round) && !roundsWithBreak[spec.Round]:
			roundsWithBreak[spec.Round] = true
			breaks = append(breaks, event.PlannedBreak{
				MatchType: field.MatchPlayoff, BeforeMatchKey: spec.Key, Seconds: fieldBreakSeconds, Label: fieldBreakLabel,
			})
		}
	}
	return matches, breaks, nil
}

// GeneratePlayoffs builds the bracket and all its matches from the alliances.
// With timing, every match gets its time and the breaks are planned; without it,
// the matches have no time and no breaks.
func (s *Service) GeneratePlayoffs(ctx context.Context, format playoff.Format, timing *PlayoffTiming) (*playoff.Bracket, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	started, err := playoffStarted(ctx, tx)
	if err != nil {
		return nil, err
	}
	if started {
		return nil, messages.Wrap(event.ErrConflict, "playoff.started")
	}
	alliances, err := event.ListAlliances(ctx, tx)
	if err != nil {
		return nil, err
	}
	bracket, err := playoff.Generate(format, len(alliances))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", event.ErrInvalid, err)
	}
	document, err := json.Marshal(storedBracket{Format: format, Bracket: bracket})
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM matches WHERE match_type = 'playoff'`); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO playoff_bracket (id, document) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET document = excluded.document`, string(document)); err != nil {
		return nil, err
	}

	specs := playoffMatchSpecs(bracket)
	breakBefore := map[string]int{}
	if timing != nil {
		if timing.Interval <= 0 {
			return nil, messages.Wrap(event.ErrInvalid, "playoff.invalid_gap")
		}
		known := make(map[string]bool, len(specs))
		for _, spec := range specs {
			known[spec.Key] = true
		}
		for _, planned := range timing.Breaks {
			if !known[planned.BeforeMatchKey] {
				return nil, messages.Wrap(event.ErrInvalid, "playoff.no_such_match", "match", planned.BeforeMatchKey)
			}
			breakBefore[planned.BeforeMatchKey] = planned.Seconds
		}
	}
	var at time.Time
	if timing != nil {
		at = timing.Start
	}
	for i, spec := range specs {
		var scheduled int64
		if timing != nil {
			at = at.Add(time.Duration(breakBefore[spec.Key]) * time.Second)
			scheduled = at.Unix()
			at = at.Add(timing.Interval)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO matches (match_key, match_type, number, label, scheduled_time, set_key, set_match, hidden)
			VALUES (?, 'playoff', ?, ?, ?, ?, ?, 1)`,
			spec.Key, i+1, spec.Label, scheduled, spec.setKey, spec.setMatch); err != nil {
			return nil, err
		}
	}
	var breaks []event.PlannedBreak
	if timing != nil {
		breaks = timing.Breaks
	}
	if err := event.ReplacePlannedBreaks(ctx, tx, field.MatchPlayoff, breaks); err != nil {
		return nil, err
	}
	if err := applyBracket(ctx, tx, playoff.Results{}); err != nil {
		return nil, err
	}
	// The playoff type travels with the alliances.
	if err := event.MarkChanged(ctx, tx, s.now(), "", event.SectionAlliances, event.SectionMatches); err != nil {
		return nil, err
	}
	return bracket, tx.Commit()
}

type storedBracket struct {
	Format  playoff.Format   `json:"format"`
	Bracket *playoff.Bracket `json:"bracket"`
}

func loadBracket(ctx context.Context, q event.Querier) (*storedBracket, error) {
	var document string
	err := q.QueryRowContext(ctx, `SELECT document FROM playoff_bracket WHERE id = 1`).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stored storedBracket
	if err := json.Unmarshal([]byte(document), &stored); err != nil {
		return nil, err
	}
	return &stored, nil
}

// StoredBracket returns the generated bracket and its format, or a nil bracket
// before playoffs are generated.
func StoredBracket(ctx context.Context, q event.Querier) (*playoff.Bracket, playoff.Format, error) {
	stored, err := loadBracket(ctx, q)
	if err != nil || stored == nil {
		return nil, "", err
	}
	return stored.Bracket, stored.Format, nil
}

// Playoffs describes the current bracket and its progress.
type Playoffs struct {
	Format     playoff.Format      `json:"format"`
	Bracket    *playoff.Bracket    `json:"bracket"`
	Resolution *playoff.Resolution `json:"resolution"`
}

// Playoffs returns the bracket state, or nil before one exists.
func (s *Service) Playoffs(ctx context.Context) (*Playoffs, error) {
	stored, err := loadBracket(ctx, s.db)
	if err != nil || stored == nil {
		return nil, err
	}
	outcomes, err := postedOutcomes(ctx, s.db)
	if err != nil {
		return nil, err
	}
	resolution, err := stored.Bracket.Resolve(outcomes)
	if err != nil {
		return nil, err
	}
	return &Playoffs{Format: stored.Format, Bracket: stored.Bracket, Resolution: resolution}, nil
}

// postedOutcomes reads the winners stored on playoff matches. Winners are only
// stored on Post, so these are the posted outcomes.
func postedOutcomes(ctx context.Context, q event.Querier) (playoff.Results, error) {
	matches, err := event.ListMatches(ctx, q, field.MatchPlayoff)
	if err != nil {
		return nil, err
	}
	outcomes := playoff.Results{}
	for _, match := range matches {
		if match.Winner != "" {
			outcomes[match.SetKey] = append(outcomes[match.SetKey], playoff.MatchOutcome{
				MatchNumber: match.SetMatch, Winner: playoff.Side(match.Winner),
			})
		}
	}
	return outcomes, nil
}

// applyBracket resolves the bracket and updates who plays in each unplayed match.
func applyBracket(ctx context.Context, tx *sql.Tx, outcomes playoff.Results) error {
	stored, err := loadBracket(ctx, tx)
	if err != nil {
		return err
	}
	if stored == nil {
		return nil
	}
	resolution, err := stored.Bracket.Resolve(outcomes)
	if err != nil {
		return fmt.Errorf("%w: %w", event.ErrConflict, err)
	}
	alliances, err := event.ListAlliances(ctx, tx)
	if err != nil {
		return err
	}
	winners, finalists := finishingTeams(alliances, resolution)
	if err := event.ReplacePlayoffAwards(ctx, tx, winners, finalists); err != nil {
		return err
	}
	settings, err := event.GetSettings(ctx, tx)
	if err != nil {
		return err
	}
	matches, err := event.ListMatches(ctx, tx, field.MatchPlayoff)
	if err != nil {
		return err
	}
	states := make(map[string]playoff.ContestState, len(resolution.Contests))
	for _, state := range resolution.Contests {
		states[state.SetKey] = state
	}
	lastLineups := map[int][]int{}
	for _, match := range matches {
		state, ok := states[match.SetKey]
		if !ok {
			return fmt.Errorf("match %s is not in the bracket", match.Key)
		}
		hidden := !slices.Contains(state.VisibleMatches, match.SetMatch)
		// A played match shows the lineup it was played with, which becomes that
		// alliance's default for its next match.
		var teams [field.NumStations]int
		result, err := published(ctx, tx, match.Key)
		if err != nil {
			return err
		}
		if result != nil {
			teams = result.Teams
			lastLineups[state.RedSeed] = teams[:3]
			lastLineups[state.BlueSeed] = teams[3:]
		} else {
			teams = lineup(alliances, lastLineups, state.RedSeed, state.BlueSeed, settings.TeamsPerAlliance)
		}
		data, err := json.Marshal(teams)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE matches SET red_seed = ?, blue_seed = ?, hidden = ?, teams = ? WHERE match_key = ?`,
			state.RedSeed, state.BlueSeed, hidden, string(data), match.Key); err != nil {
			return err
		}
	}
	return nil
}

// finishingTeams returns the winning and the finalist alliance's teams, backups
// included, once the bracket is decided, and nothing before.
func finishingTeams(alliances []event.Alliance, resolution *playoff.Resolution) (winners, finalists []int) {
	if !resolution.Complete {
		return nil, nil
	}
	members := func(seed int) []int {
		if seed < 1 || seed > len(alliances) {
			return nil
		}
		return alliances[seed-1].Members()
	}
	return members(resolution.ChampionSeed), members(resolution.FinalistSeed)
}

// lineup defaults to each alliance's last lineup, as the manual says, or else its
// first picks, as many as play at once. Staff can change it when loading the match.
func lineup(alliances []event.Alliance, lastLineups map[int][]int, redSeed, blueSeed, teamsPerAlliance int) [field.NumStations]int {
	var teams [field.NumStations]int
	fill := func(seed, offset int) {
		if seed < 1 || seed > len(alliances) {
			return
		}
		if last, played := lastLineups[seed]; played {
			copy(teams[offset:offset+3], last)
			return
		}
		copy(teams[offset:offset+teamsPerAlliance], alliances[seed-1].Picks)
	}
	fill(redSeed, 0)
	fill(blueSeed, 3)
	return teams
}

// AddBackups makes any team in a playoff match's lineup that is outside its alliance a
// backup member, within the event's limit. Who may be called is the head referee's
// decision, so only impossibilities are refused.
func (s *Service) AddBackups(ctx context.Context, key string, teams [field.NumStations]int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	match, err := event.GetMatch(ctx, tx, key)
	if err != nil {
		return err
	}
	if match.Type != field.MatchPlayoff {
		return messages.Wrap(event.ErrConflict, "playoff.backups_only")
	}
	alliances, err := event.ListAlliances(ctx, tx)
	if err != nil {
		return err
	}
	settings, err := event.GetSettings(ctx, tx)
	if err != nil {
		return err
	}
	known, err := event.ListTeams(ctx, tx)
	if err != nil {
		return err
	}
	for i, team := range teams {
		if team == 0 {
			continue
		}
		seed := match.RedSeed
		if i >= field.NumStations/2 {
			seed = match.BlueSeed
		}
		if seed < 1 || seed > len(alliances) {
			return messages.Wrap(event.ErrConflict, "flow.alliances_unknown")
		}
		alliance := &alliances[seed-1]
		if slices.Contains(alliance.Members(), team) {
			continue
		}
		for _, other := range alliances {
			if slices.Contains(other.Members(), team) {
				return messages.Wrap(event.ErrInvalid, "playoff.team_in_alliance", "team", team, "alliance", other.Seed)
			}
		}
		if !slices.ContainsFunc(known, func(candidate event.Team) bool { return candidate.Number == team }) {
			return messages.Wrap(event.ErrInvalid, "team.not_in_event", "team", team)
		}
		if len(alliance.Backups) >= settings.BackupLimit {
			return messages.Wrap(event.ErrConflict, "playoff.backup_limit", "alliance", seed, "limit", settings.BackupLimit)
		}
		alliance.Backups = append(alliance.Backups, team)
		if err := storeBackups(ctx, tx, *alliance); err != nil {
			return err
		}
		if err := event.MarkChanged(ctx, tx, s.now(), key, event.SectionAlliances); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RemoveBackup takes back a backup team that has not played, such as a mistyped number.
func (s *Service) RemoveBackup(ctx context.Context, seed, team int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	alliances, err := event.ListAlliances(ctx, tx)
	if err != nil {
		return err
	}
	if seed < 1 || seed > len(alliances) || !slices.Contains(alliances[seed-1].Backups, team) {
		return event.ErrNotFound
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.teams FROM match_results r JOIN matches m ON m.match_key = r.match_key
		WHERE m.match_type = 'playoff'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var played [field.NumStations]int
		if err := json.Unmarshal([]byte(data), &played); err != nil {
			return err
		}
		if slices.Contains(played[:], team) {
			return messages.Wrap(event.ErrConflict, "playoff.team_has_played", "team", team)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	alliance := alliances[seed-1]
	alliance.Backups = slices.DeleteFunc(alliance.Backups, func(candidate int) bool { return candidate == team })
	if err := storeBackups(ctx, tx, alliance); err != nil {
		return err
	}
	if err := event.MarkChanged(ctx, tx, s.now(), "", event.SectionAlliances); err != nil {
		return err
	}
	return tx.Commit()
}

func storeBackups(ctx context.Context, tx *sql.Tx, alliance event.Alliance) error {
	data, err := json.Marshal(alliance.Backups)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE alliances SET backups = ? WHERE seed = ?`, string(data), alliance.Seed)
	return err
}

// bracketState captures progress before a change, so applyAndGuard can tell what
// the change did. It is nil outside playoffs.
func bracketState(ctx context.Context, q event.Querier, t field.MatchType) (*playoff.Resolution, error) {
	if t != field.MatchPlayoff {
		return nil, nil
	}
	stored, err := loadBracket(ctx, q)
	if err != nil || stored == nil {
		return nil, err
	}
	outcomes, err := postedOutcomes(ctx, q)
	if err != nil {
		return nil, err
	}
	return stored.Bracket.Resolve(outcomes)
}

// applyAndGuard recomputes after a result changes, and refuses a playoff change
// that alters who advanced once the next round has already been played.
func applyAndGuard(ctx context.Context, tx *sql.Tx, match event.Match, before *playoff.Resolution) error {
	if err := recompute(ctx, tx, match.Type); err != nil {
		return err
	}
	if match.Type != field.MatchPlayoff || before == nil {
		return nil
	}
	stored, err := loadBracket(ctx, tx)
	if err != nil {
		return err
	}
	outcomes, err := postedOutcomes(ctx, tx)
	if err != nil {
		return err
	}
	after, err := stored.Bracket.Resolve(outcomes)
	if err != nil {
		return fmt.Errorf("%w: %w", event.ErrConflict, err)
	}
	if !playoff.AdvancementChanged(before, after, match.SetKey) {
		return nil
	}
	played := make(map[string]int, len(before.Contests))
	for _, state := range before.Contests {
		played[state.SetKey] = state.Played
	}
	for _, contest := range stored.Bracket.Contests {
		for _, source := range []playoff.Source{contest.SourceA, contest.SourceB} {
			if source.Kind != playoff.SourceSeed && source.SetKey == match.SetKey && played[contest.SetKey] > 0 {
				return messages.Wrap(event.ErrConflict, "playoff.would_change_advance", "match", contest.Label)
			}
		}
	}
	return nil
}
