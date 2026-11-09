// Package results owns what happens to a score after the match: the draft,
// Commit, Post, later edits, and everything derived from official results.
//
// Rankings and brackets are always recomputed from committed results inside the
// same transaction that changes them, so a failure can never leave a result
// without its consequences, or the reverse.
package results

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
)

const (
	statusDraft     = "draft"
	statusCommitted = "committed"
)

// Result is one play of a match.
type Result struct {
	ID          int64                   `json:"id"`
	MatchKey    string                  `json:"matchKey"`
	PlayNumber  int                     `json:"playNumber"`
	Status      string                  `json:"status"`
	Doc         scoring.Document        `json:"score"`
	Teams       [field.NumStations]int  `json:"teams"`
	Surrogates  [field.NumStations]bool `json:"surrogates"`
	StartedAt   int64                   `json:"startedAt,omitempty"`
	ConfirmedBy string                  `json:"confirmedBy,omitempty"`
	CommitNote  string                  `json:"commitNote,omitempty"`
	CommittedAt int64                   `json:"committedAt,omitempty"`
	PostedAt    int64                   `json:"postedAt,omitempty"`
}

// Posted reports whether the result has been made public.
func (r Result) Posted() bool {
	return r.PostedAt != 0
}

// Edit is one recorded change to a committed result.
type Edit struct {
	At      int64           `json:"at"`
	Actor   string          `json:"actor"`
	Comment string          `json:"comment"`
	Before  json.RawMessage `json:"before"`
	After   json.RawMessage `json:"after"`
}

// Service changes results.
type Service struct {
	db  *sql.DB
	now func() time.Time
}

// NewService returns a Service on db.
func NewService(db *sql.DB) *Service {
	return &Service{db: db, now: time.Now}
}

const resultColumns = `id, match_key, play_number, status, red_score, blue_score, cards, teams, surrogates,
	started_at, confirmed_by, commit_note, committed_at, posted_at`

func scanResult(scan func(...any) error) (Result, error) {
	var r Result
	var red, blue, cards, teams, surrogates string
	if err := scan(&r.ID, &r.MatchKey, &r.PlayNumber, &r.Status, &red, &blue, &cards, &teams, &surrogates,
		&r.StartedAt, &r.ConfirmedBy, &r.CommitNote, &r.CommittedAt, &r.PostedAt); err != nil {
		return Result{}, err
	}
	for _, part := range []struct {
		data   string
		target any
	}{
		{red, &r.Doc.Red}, {blue, &r.Doc.Blue}, {cards, &r.Doc.Cards}, {teams, &r.Teams}, {surrogates, &r.Surrogates},
	} {
		if err := json.Unmarshal([]byte(part.data), part.target); err != nil {
			return Result{}, fmt.Errorf("result %s play %d: %w", r.MatchKey, r.PlayNumber, err)
		}
	}
	return r, nil
}

func marshalDoc(doc scoring.Document) (red, blue, cards string, err error) {
	if doc.Cards == nil {
		doc.Cards = map[string]scoring.Card{}
	}
	parts := make([]string, 3)
	for i, value := range []any{doc.Red, doc.Blue, doc.Cards} {
		data, err := json.Marshal(value)
		if err != nil {
			return "", "", "", err
		}
		parts[i] = string(data)
	}
	return parts[0], parts[1], parts[2], nil
}

// SaveDraft stores a finished match awaiting review, as a new play.
func (s *Service) SaveDraft(ctx context.Context, m event.Match, doc scoring.Document, startedAt int64) (Result, error) {
	red, blue, cards, err := marshalDoc(doc)
	if err != nil {
		return Result{}, err
	}
	teams, err := json.Marshal(m.Teams)
	if err != nil {
		return Result{}, err
	}
	surrogates, err := json.Marshal(m.Surrogates)
	if err != nil {
		return Result{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	play, err := nextPlay(ctx, tx, m.Key)
	if err != nil {
		return Result{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO match_results (match_key, play_number, status, red_score,
		blue_score, cards, teams, surrogates, started_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Key, play, statusDraft, red, blue, cards, string(teams), string(surrogates), startedAt); err != nil {
		return Result{}, err
	}
	result, err := pending(ctx, tx)
	if err != nil {
		return Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, err
	}
	return *result, nil
}

func nextPlay(ctx context.Context, q event.Querier, key string) (int, error) {
	var last int
	err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(play_number), 0) FROM match_results WHERE match_key = ?`, key).Scan(&last)
	return last + 1, err
}

// NextPlay returns the play number the next run of this match will get.
func (s *Service) NextPlay(ctx context.Context, key string) (int, error) {
	return nextPlay(ctx, s.db, key)
}

// UpdateDraft saves review changes, so a crash during review loses nothing.
func (s *Service) UpdateDraft(ctx context.Context, doc scoring.Document, confirmedBy string) error {
	red, blue, cards, err := marshalDoc(doc)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE match_results SET red_score = ?, blue_score = ?, cards = ?,
		confirmed_by = ? WHERE status = ?`, red, blue, cards, confirmedBy, statusDraft)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("%w: no draft to update", event.ErrConflict)
	}
	return nil
}

func pending(ctx context.Context, q event.Querier) (*Result, error) {
	r, err := scanResult(q.QueryRowContext(ctx, `SELECT `+resultColumns+` FROM match_results
		WHERE status = 'draft' OR (status = 'committed' AND posted_at = 0)
		ORDER BY id DESC LIMIT 1`).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Pending returns the result not yet posted, if any. Only one can exist, because
// no match can load until the previous result is posted or discarded.
func (s *Service) Pending(ctx context.Context) (*Result, error) {
	return pending(ctx, s.db)
}

// Discard removes the pending result, as if that play had never happened.
func (s *Service) Discard(ctx context.Context) (*Result, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := pending(ctx, tx)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("%w: no result to discard", event.ErrConflict)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM match_results WHERE id = ?`, result.ID); err != nil {
		return nil, err
	}
	if result.Status == statusCommitted {
		match, err := event.GetMatch(ctx, tx, result.MatchKey)
		if err != nil {
			return nil, err
		}
		if err := recompute(ctx, tx, match.Type); err != nil {
			return nil, err
		}
	}
	return result, tx.Commit()
}

// Commit makes the draft official and updates everything derived from it.
func (s *Service) Commit(ctx context.Context, note string) (*Result, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := pending(ctx, tx)
	if err != nil {
		return nil, err
	}
	if result == nil || result.Status != statusDraft {
		return nil, fmt.Errorf("%w: no draft to commit", event.ErrConflict)
	}
	if result.ConfirmedBy == "" {
		return nil, fmt.Errorf("%w: the head referee has not confirmed this score", event.ErrConflict)
	}
	match, err := event.GetMatch(ctx, tx, result.MatchKey)
	if err != nil {
		return nil, err
	}
	doc := normalize(match, result.Doc)
	red, blue, cards, err := marshalDoc(doc)
	if err != nil {
		return nil, err
	}

	before, err := bracketState(ctx, tx, match.Type)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE match_results SET status = ?, red_score = ?, blue_score = ?, cards = ?,
		commit_note = ?, committed_at = ? WHERE id = ?`,
		statusCommitted, red, blue, cards, note, s.now().Unix(), result.ID); err != nil {
		return nil, err
	}
	if err := applyAndGuard(ctx, tx, match, before); err != nil {
		return nil, err
	}
	committed, err := pending(ctx, tx)
	if err != nil {
		return nil, err
	}
	return committed, tx.Commit()
}

// Post makes the committed result public and records that it must be sent.
func (s *Service) Post(ctx context.Context) (*Result, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := pending(ctx, tx)
	if err != nil {
		return nil, err
	}
	if result == nil || result.Status != statusCommitted {
		return nil, fmt.Errorf("%w: no committed result to post", event.ErrConflict)
	}
	result.PostedAt = s.now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE match_results SET posted_at = ? WHERE id = ?`, result.PostedAt, result.ID); err != nil {
		return nil, err
	}
	match, err := event.GetMatch(ctx, tx, result.MatchKey)
	if err != nil {
		return nil, err
	}
	if err := enqueue(ctx, tx, match, s.now()); err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

// enqueue marks official results for upload. Practice results stay local.
func enqueue(ctx context.Context, tx *sql.Tx, match event.Match, now time.Time) error {
	var sections []string
	switch match.Type {
	case field.MatchQualification:
		sections = []string{"matches", "rankings"}
	case field.MatchPlayoff:
		sections = []string{"matches"}
	default:
		return nil
	}
	data, err := json.Marshal(sections)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE event_settings SET sync_revision = sync_revision + 1 WHERE id = 1`); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox (created_at, revision, match_key, sections)
		VALUES (?, (SELECT sync_revision FROM event_settings WHERE id = 1), ?, ?)`,
		now.Unix(), match.Key, string(data))
	return err
}

// EditResult corrects the official result of a match. The comment is required
// and every change is kept, so what happened can always be reviewed.
func (s *Service) EditResult(ctx context.Context, key string, doc scoring.Document, actor, comment string) error {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return fmt.Errorf("%w: a comment is required to edit a result", event.ErrInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	open, err := pending(ctx, tx)
	if err != nil {
		return err
	}
	if open != nil && open.MatchKey == key {
		return fmt.Errorf("%w: %s 有未公布的成績，請先公布或放棄", event.ErrConflict, key)
	}
	match, err := event.GetMatch(ctx, tx, key)
	if err != nil {
		return err
	}
	current, err := official(ctx, tx, key)
	if err != nil {
		return err
	}
	if current == nil {
		return fmt.Errorf("%w: match %s has no committed result", event.ErrConflict, key)
	}
	before, err := bracketState(ctx, tx, match.Type)
	if err != nil {
		return err
	}

	normalized := normalize(match, doc)
	red, blue, cards, err := marshalDoc(normalized)
	if err != nil {
		return err
	}
	beforeDoc, err := json.Marshal(current.Doc)
	if err != nil {
		return err
	}
	afterDoc, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE match_results SET red_score = ?, blue_score = ?, cards = ? WHERE id = ?`,
		red, blue, cards, current.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO score_edits (result_id, at, actor, comment, before_doc, after_doc)
		VALUES (?, ?, ?, ?, ?, ?)`, current.ID, s.now().Unix(), actor, comment, string(beforeDoc), string(afterDoc)); err != nil {
		return err
	}
	if err := applyAndGuard(ctx, tx, match, before); err != nil {
		return err
	}
	if current.Posted() {
		if err := enqueue(ctx, tx, match, s.now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Edits returns the change history of a match's official result.
func (s *Service) Edits(ctx context.Context, key string) ([]Edit, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.at, e.actor, e.comment, e.before_doc, e.after_doc
		FROM score_edits e JOIN match_results r ON r.id = e.result_id
		WHERE r.match_key = ? ORDER BY e.id`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	edits := []Edit{}
	for rows.Next() {
		var e Edit
		var before, after string
		if err := rows.Scan(&e.At, &e.Actor, &e.Comment, &before, &after); err != nil {
			return nil, err
		}
		e.Before, e.After = json.RawMessage(before), json.RawMessage(after)
		edits = append(edits, e)
	}
	return edits, rows.Err()
}

func official(ctx context.Context, q event.Querier, key string) (*Result, error) {
	r, err := scanResult(q.QueryRowContext(ctx, `SELECT `+resultColumns+` FROM match_results
		WHERE match_key = ? AND status = 'committed' ORDER BY play_number DESC LIMIT 1`, key).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Official returns a match's official result, or nil.
func (s *Service) Official(ctx context.Context, key string) (*Result, error) {
	return official(ctx, s.db, key)
}

// normalize applies rules that follow from the cards. In playoffs a red card or
// disqualification on any team loses the match for the whole alliance.
func normalize(match event.Match, doc scoring.Document) scoring.Document {
	if match.Type != field.MatchPlayoff {
		doc.Red.PlayoffDQ, doc.Blue.PlayoffDQ = false, false
		return doc
	}
	disqualifies := func(team int) bool {
		card := doc.Cards[strconv.Itoa(team)]
		return team != 0 && (card == scoring.CardRed || card == scoring.CardDQ)
	}
	doc.Red.PlayoffDQ = slices.ContainsFunc(match.Teams[:3], disqualifies)
	doc.Blue.PlayoffDQ = slices.ContainsFunc(match.Teams[3:], disqualifies)
	return doc
}

// CarriedYellows lists teams holding a yellow card from earlier matches of the
// same type. A red card counts too, since it also carries as a yellow. The match
// being played is excluded: a replay starts clean of its own earlier cards.
func (s *Service) CarriedYellows(ctx context.Context, t field.MatchType, exclude string) (map[int]bool, error) {
	carried := map[int]bool{}
	if t != field.MatchQualification && t != field.MatchPlayoff {
		return carried, nil
	}
	matches, err := event.ListMatches(ctx, s.db, t)
	if err != nil {
		return nil, err
	}
	for _, match := range matches {
		if match.Key == exclude {
			continue
		}
		result, err := official(ctx, s.db, match.Key)
		if err != nil {
			return nil, err
		}
		if result == nil {
			continue
		}
		for team, card := range result.Doc.Cards {
			if card == scoring.CardYellow || card == scoring.CardRed {
				number, err := strconv.Atoi(team)
				if err != nil {
					return nil, fmt.Errorf("match %s: bad card key %q", match.Key, team)
				}
				carried[number] = true
			}
		}
	}
	return carried, nil
}

// Thresholds returns the event's ranking point goals.
func Thresholds(ctx context.Context, q event.Querier) (frc2026.Thresholds, error) {
	settings, err := event.GetSettings(ctx, q)
	if err != nil {
		return frc2026.Thresholds{}, err
	}
	return frc2026.Thresholds{
		Energized:    settings.EnergizedGoal,
		Supercharged: settings.SuperchargedGoal,
		Traversal:    settings.TraversalGoal,
	}, nil
}

// recompute rebuilds everything derived from committed results of one type.
func recompute(ctx context.Context, tx *sql.Tx, t field.MatchType) error {
	thresholds, err := Thresholds(ctx, tx)
	if err != nil {
		return err
	}
	matches, err := event.ListMatches(ctx, tx, t)
	if err != nil {
		return err
	}
	var entries []frc2026.TeamMatch
	outcomes := playoff.Results{}
	for _, match := range matches {
		result, err := official(ctx, tx, match.Key)
		if err != nil {
			return err
		}
		if result == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE matches SET winner = '', tiebreak_reason = '' WHERE match_key = ?`, match.Key); err != nil {
				return err
			}
			continue
		}
		redSummary := frc2026.Summarize(&result.Doc.Red, &result.Doc.Blue, thresholds)
		blueSummary := frc2026.Summarize(&result.Doc.Blue, &result.Doc.Red, thresholds)
		winner, reason := frc2026.DetermineWinner(redSummary, blueSummary, t == field.MatchPlayoff)
		if _, err := tx.ExecContext(ctx, `UPDATE matches SET winner = ?, tiebreak_reason = ? WHERE match_key = ?`,
			string(winner), reason, match.Key); err != nil {
			return err
		}
		switch t {
		case field.MatchQualification:
			entries = appendEntries(entries, *result, redSummary, blueSummary)
		case field.MatchPlayoff:
			outcomes[match.SetKey] = append(outcomes[match.SetKey], playoff.MatchOutcome{
				MatchNumber: match.SetMatch, Winner: playoff.Side(winner),
			})
		}
	}
	switch t {
	case field.MatchQualification:
		return storeRankings(ctx, tx, entries, thresholds)
	case field.MatchPlayoff:
		return applyBracket(ctx, tx, outcomes)
	}
	return nil
}

func appendEntries(entries []frc2026.TeamMatch, result Result, red, blue frc2026.Summary) []frc2026.TeamMatch {
	for i, team := range result.Teams {
		if team == 0 || result.Surrogates[i] {
			continue
		}
		own, opponent := red, blue
		if i >= 3 {
			own, opponent = blue, red
		}
		card := result.Doc.Cards[strconv.Itoa(team)]
		entries = append(entries, frc2026.TeamMatch{
			Team: team, Own: own, Opponent: opponent,
			Disqualified: card == scoring.CardRed || card == scoring.CardDQ,
		})
	}
	return entries
}

func storeRankings(ctx context.Context, tx *sql.Tx, entries []frc2026.TeamMatch, thresholds frc2026.Thresholds) error {
	teams, err := event.ListTeams(ctx, tx)
	if err != nil {
		return err
	}
	numbers := make([]int, len(teams))
	for i, team := range teams {
		numbers[i] = team.Number
	}
	var seed int64
	if err := tx.QueryRowContext(ctx, `SELECT ranking_seed FROM event_settings WHERE id = 1`).Scan(&seed); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM rankings`); err != nil {
		return err
	}
	for _, ranking := range frc2026.ComputeRankings(entries, numbers, thresholds, seed) {
		document, err := json.Marshal(ranking)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO rankings (team, rank, document) VALUES (?, ?, ?)`,
			ranking.Team, ranking.Rank, string(document)); err != nil {
			return err
		}
	}
	return nil
}

// Rankings returns the qualification rankings in rank order.
func (s *Service) Rankings(ctx context.Context) ([]frc2026.Ranking, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT document FROM rankings ORDER BY rank`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rankings := []frc2026.Ranking{}
	for rows.Next() {
		var document string
		if err := rows.Scan(&document); err != nil {
			return nil, err
		}
		var ranking frc2026.Ranking
		if err := json.Unmarshal([]byte(document), &ranking); err != nil {
			return nil, err
		}
		rankings = append(rankings, ranking)
	}
	return rankings, rows.Err()
}
