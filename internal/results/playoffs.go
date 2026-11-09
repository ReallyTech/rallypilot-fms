package results

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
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
			return fmt.Errorf("%w: alliance seeds must run from 1 without gaps", event.ErrInvalid)
		}
		if len(alliance.Picks) == 0 || len(alliance.Picks) > maxAllianceSize {
			return fmt.Errorf("%w: alliance %d needs 1 to %d teams", event.ErrInvalid, alliance.Seed, maxAllianceSize)
		}
		members := alliance.Picks
		if alliance.Backup != 0 {
			members = append(slices.Clone(members), alliance.Backup)
		}
		for _, team := range members {
			if seen[team] {
				return fmt.Errorf("%w: team %d is in two alliances", event.ErrInvalid, team)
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
		return fmt.Errorf("%w: playoffs have started", event.ErrConflict)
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
			return fmt.Errorf("%w: team %d is not in this event", event.ErrInvalid, team)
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO alliances (seed, picks, backup) VALUES (?, ?, ?)`,
			alliance.Seed, string(picks), alliance.Backup); err != nil {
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
	return tx.Commit()
}

// GeneratePlayoffs builds the bracket and all its matches from the alliances.
func (s *Service) GeneratePlayoffs(ctx context.Context, format playoff.Format) (*playoff.Bracket, error) {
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
		return nil, fmt.Errorf("%w: playoffs have started", event.ErrConflict)
	}
	alliances, err := event.ListAlliances(ctx, tx)
	if err != nil {
		return nil, err
	}
	bracket, err := playoff.Generate(format, len(alliances))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", event.ErrInvalid, err)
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

	number := 0
	for _, contest := range bracket.Contests {
		for set := 1; set <= contest.MaxMatchNumber; set++ {
			number++
			label := contest.Label
			if contest.MaxMatchNumber > 1 {
				label = fmt.Sprintf("%s-%d", contest.Label, set)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO matches (match_key, match_type, number, label, set_key, set_match, hidden)
				VALUES (?, 'playoff', ?, ?, ?, ?, 1)`,
				fmt.Sprintf("%sm%d", contest.SetKey, set), number, label, contest.SetKey, set); err != nil {
				return nil, err
			}
		}
	}
	if err := applyBracket(ctx, tx, playoff.Results{}); err != nil {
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
	outcomes, err := committedOutcomes(ctx, s.db)
	if err != nil {
		return nil, err
	}
	resolution, err := stored.Bracket.Resolve(outcomes)
	if err != nil {
		return nil, err
	}
	return &Playoffs{Format: stored.Format, Bracket: stored.Bracket, Resolution: resolution}, nil
}

// committedOutcomes reads the winners already stored on playoff matches.
func committedOutcomes(ctx context.Context, q event.Querier) (playoff.Results, error) {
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
		return fmt.Errorf("%w: %v", event.ErrConflict, err)
	}
	alliances, err := event.ListAlliances(ctx, tx)
	if err != nil {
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
	for _, match := range matches {
		state, ok := states[match.SetKey]
		if !ok {
			return fmt.Errorf("match %s is not in the bracket", match.Key)
		}
		hidden := !slices.Contains(state.VisibleMatches, match.SetMatch)
		// A played match keeps the lineup it was played with.
		teams := match.Teams
		if match.Winner == "" {
			teams = lineup(alliances, state.RedSeed, state.BlueSeed, settings.TeamsPerAlliance)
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

// lineup defaults to each alliance's first picks, as many as play at once. Staff
// can change it when loading the match.
func lineup(alliances []event.Alliance, redSeed, blueSeed, teamsPerAlliance int) [field.NumStations]int {
	var teams [field.NumStations]int
	fill := func(seed, offset int) {
		if seed < 1 || seed > len(alliances) {
			return
		}
		copy(teams[offset:offset+teamsPerAlliance], alliances[seed-1].Picks)
	}
	fill(redSeed, 0)
	fill(blueSeed, 3)
	return teams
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
	outcomes, err := committedOutcomes(ctx, q)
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
	outcomes, err := committedOutcomes(ctx, tx)
	if err != nil {
		return err
	}
	after, err := stored.Bracket.Resolve(outcomes)
	if err != nil {
		return fmt.Errorf("%w: %v", event.ErrConflict, err)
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
				return fmt.Errorf("%w: this would change who advanced to %s, which has already been played",
					event.ErrConflict, contest.Label)
			}
		}
	}
	return nil
}
