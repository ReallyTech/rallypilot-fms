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
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/games"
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
	// OnChange, when set, hears that an edited result moved the rankings.
	OnChange func(string)
	db       *sql.DB
	now      func() time.Time
}

// NewService returns a Service on db.
func NewService(db *sql.DB) *Service {
	return &Service{db: db, now: time.Now}
}

const resultColumns = `id, match_key, play_number, status, score, fouls, rule_calls, cards, red_disqualified,
	blue_disqualified, teams, surrogates, started_at, confirmed_by, commit_note, committed_at, posted_at`

func scanResult(scan func(...any) error) (Result, error) {
	var r Result
	var score, fouls, foulList, cards, teams, surrogates string
	if err := scan(&r.ID, &r.MatchKey, &r.PlayNumber, &r.Status, &score, &fouls, &foulList, &cards,
		&r.Doc.RedDisqualified, &r.Doc.BlueDisqualified, &teams, &surrogates,
		&r.StartedAt, &r.ConfirmedBy, &r.CommitNote, &r.CommittedAt, &r.PostedAt); err != nil {
		return Result{}, err
	}
	r.Doc.Season = json.RawMessage(score)
	for _, part := range []struct {
		data   string
		target any
	}{
		{fouls, &r.Doc.Fouls}, {foulList, &r.Doc.FoulList}, {cards, &r.Doc.Cards}, {teams, &r.Teams}, {surrogates, &r.Surrogates},
	} {
		if err := json.Unmarshal([]byte(part.data), part.target); err != nil {
			return Result{}, fmt.Errorf("result %s play %d: %w", r.MatchKey, r.PlayNumber, err)
		}
	}
	return r, nil
}

// storedDoc is a document in its database columns. The foul list lives in the
// rule_calls column, named from when only fouls with a rule were listed.
type storedDoc struct {
	score, fouls, foulList, cards string
	redDQ, blueDQ                 bool
}

func marshalDoc(doc scoring.Document) (storedDoc, error) {
	if doc.Cards == nil {
		doc.Cards = map[string]scoring.Card{}
	}
	if doc.FoulList == nil {
		doc.FoulList = []scoring.Foul{}
	}
	parts := make([]string, 3)
	for i, value := range []any{doc.Fouls, doc.FoulList, doc.Cards} {
		data, err := json.Marshal(value)
		if err != nil {
			return storedDoc{}, err
		}
		parts[i] = string(data)
	}
	return storedDoc{
		score: string(doc.Season), fouls: parts[0], foulList: parts[1], cards: parts[2],
		redDQ: doc.RedDisqualified, blueDQ: doc.BlueDisqualified,
	}, nil
}

// LastStartedAt returns when the newest play of a match started, as Unix
// seconds, or zero when it has never been played.
func (s *Service) LastStartedAt(ctx context.Context, matchKey string) (int64, error) {
	var startedAt int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(started_at), 0) FROM match_results WHERE match_key = ?`, matchKey).Scan(&startedAt)
	return startedAt, err
}

// SaveDraft stores a finished match awaiting review, as a new play.
func (s *Service) SaveDraft(ctx context.Context, m event.Match, doc scoring.Document, startedAt int64) (Result, error) {
	stored, err := marshalDoc(doc)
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
	if _, err := tx.ExecContext(ctx, `INSERT INTO match_results (match_key, play_number, status, score, fouls,
		rule_calls, cards, red_disqualified, blue_disqualified, teams, surrogates, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Key, play, statusDraft, stored.score, stored.fouls, stored.foulList, stored.cards, stored.redDQ, stored.blueDQ,
		string(teams), string(surrogates), startedAt); err != nil {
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
	stored, err := marshalDoc(doc)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE match_results SET score = ?, fouls = ?, rule_calls = ?, cards = ?,
		confirmed_by = ? WHERE status = ?`,
		stored.score, stored.fouls, stored.foulList, stored.cards, confirmedBy, statusDraft)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return messages.Wrap(event.ErrConflict, "results.no_draft")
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
		return nil, messages.Wrap(event.ErrConflict, "results.nothing_to_discard")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM match_results WHERE id = ?`, result.ID); err != nil {
		return nil, err
	}
	// Nothing derived depends on an unposted result, so nothing else changes.
	return result, tx.Commit()
}

// Commit makes the draft official. Winners, rankings and playoff advancement wait
// for Post, so nothing public changes until the result is published.
func (s *Service) Commit(ctx context.Context, note string) (*Result, error) {
	return s.commit(ctx, note, true)
}

// CommitUnconfirmed makes the draft official without the head referee's
// confirmation, when the scorekeeper has chosen to go ahead without it. The
// result keeps no confirmer, which records that nobody confirmed it.
func (s *Service) CommitUnconfirmed(ctx context.Context, note string) (*Result, error) {
	return s.commit(ctx, note, false)
}

func (s *Service) commit(ctx context.Context, note string, requireConfirmation bool) (*Result, error) {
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
		return nil, messages.Wrap(event.ErrConflict, "results.no_draft_to_commit")
	}
	if requireConfirmation && result.ConfirmedBy == "" {
		return nil, messages.Wrap(event.ErrConflict, "results.head_ref_unconfirmed")
	}
	match, err := event.GetMatch(ctx, tx, result.MatchKey)
	if err != nil {
		return nil, err
	}
	stored, err := marshalDoc(normalize(match, result.Teams, result.Doc))
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE match_results SET status = ?, cards = ?, red_disqualified = ?, blue_disqualified = ?,
		commit_note = ?, committed_at = ? WHERE id = ?`,
		statusCommitted, stored.cards, stored.redDQ, stored.blueDQ, note, s.now().Unix(), result.ID); err != nil {
		return nil, err
	}
	committed, err := pending(ctx, tx)
	if err != nil {
		return nil, err
	}
	return committed, tx.Commit()
}

// Post makes the committed result public: it updates the winner, rankings and
// playoff advancement, and records that external sites must be told.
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
		return nil, messages.Wrap(event.ErrConflict, "results.nothing_to_post")
	}
	match, err := event.GetMatch(ctx, tx, result.MatchKey)
	if err != nil {
		return nil, err
	}
	before, err := bracketState(ctx, tx, match.Type)
	if err != nil {
		return nil, err
	}
	result.PostedAt = s.now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE match_results SET posted_at = ? WHERE id = ?`, result.PostedAt, result.ID); err != nil {
		return nil, err
	}
	if err := applyAndGuard(ctx, tx, match, before); err != nil {
		return nil, err
	}
	if err := enqueue(ctx, tx, match, s.now()); err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

// enqueue marks official results for upload. Practice results stay local.
func enqueue(ctx context.Context, tx *sql.Tx, match event.Match, now time.Time) error {
	switch match.Type {
	case field.MatchQualification:
		return event.MarkChanged(ctx, tx, now, match.Key, event.SectionMatches, event.SectionRankings)
	case field.MatchPlayoff:
		// A playoff result moves alliances forward, which changes later matches.
		return event.MarkChanged(ctx, tx, now, match.Key, event.SectionMatches)
	default:
		return nil
	}
}

// EditResult corrects the official result of a match. The comment is required
// and every change is kept, so what happened can always be reviewed.
func (s *Service) EditResult(ctx context.Context, key string, doc scoring.Document, actor, comment string) error {
	defer func() {
		if s.OnChange != nil {
			s.OnChange("matchLoad")
		}
	}()
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return messages.Wrap(event.ErrInvalid, "results.comment_required")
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
		return messages.Wrap(event.ErrConflict, "results.unposted", "match", key)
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
		return messages.Wrap(event.ErrConflict, "results.not_committed", "match", key)
	}
	before, err := bracketState(ctx, tx, match.Type)
	if err != nil {
		return err
	}

	rules, err := LoadRules(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := rules.Totals(doc); err != nil {
		return fmt.Errorf("%w: %v", event.ErrInvalid, err)
	}
	normalized := normalize(match, current.Teams, doc)
	stored, err := marshalDoc(normalized)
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
	if _, err := tx.ExecContext(ctx, `UPDATE match_results SET score = ?, fouls = ?, rule_calls = ?, cards = ?,
		red_disqualified = ?, blue_disqualified = ? WHERE id = ?`,
		stored.score, stored.fouls, stored.foulList, stored.cards, stored.redDQ, stored.blueDQ, current.ID); err != nil {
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

// CorrectScore applies one game command to a correction not saved yet, so the
// correction form scores with the same buttons as the match did. It stores
// nothing; EditResult saves the finished correction.
func (s *Service) CorrectScore(ctx context.Context, key string, doc scoring.Document, command string,
	alliance scoring.Alliance, args json.RawMessage) (scoring.Document, scoring.Live, error) {
	match, err := event.GetMatch(ctx, s.db, key)
	if err != nil {
		return scoring.Document{}, scoring.Live{}, err
	}
	rules, err := LoadRules(ctx, s.db)
	if err != nil {
		return scoring.Document{}, scoring.Live{}, err
	}
	red, blue := [3]int(match.Teams[:3]), [3]int(match.Teams[3:])
	corrected, live, err := rules.Correct(doc, red, blue, command, alliance, args)
	if err != nil {
		return scoring.Document{}, scoring.Live{}, fmt.Errorf("%w: %v", event.ErrInvalid, err)
	}
	live.MatchKey = key
	return corrected, live, nil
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

// Official returns a match's official result, or nil. It may not be posted yet.
func (s *Service) Official(ctx context.Context, key string) (*Result, error) {
	return official(ctx, s.db, key)
}

// published returns the latest posted play of a match, or nil. Everything the
// public can see is derived from these, so a committed result stays private until
// Post, even when it replays a match that already has a posted result.
func published(ctx context.Context, q event.Querier, key string) (*Result, error) {
	r, err := scanResult(q.QueryRowContext(ctx, `SELECT `+resultColumns+` FROM match_results
		WHERE match_key = ? AND status = 'committed' AND posted_at > 0 ORDER BY play_number DESC LIMIT 1`, key).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// DrawSeed is the event's fixed random seed. It orders teams tied on every
// ranking column and draws the winner of a playoff tie nothing scored breaks.
func DrawSeed(ctx context.Context, q event.Querier) (int64, error) {
	var seed int64
	err := q.QueryRowContext(ctx, `SELECT ranking_seed FROM event_settings WHERE id = 1`).Scan(&seed)
	return seed, err
}

// PlayoffDraw is the last tiebreak for a playoff match, or nil for any other
// match type, which can end in a tie.
func PlayoffDraw(t field.MatchType, seed int64, matchKey string) *scoring.PlayoffDraw {
	if t != field.MatchPlayoff {
		return nil
	}
	return &scoring.PlayoffDraw{Seed: seed, MatchKey: matchKey}
}

// Published returns a match's latest posted result, or nil.
func (s *Service) Published(ctx context.Context, key string) (*Result, error) {
	return published(ctx, s.db, key)
}

// PublishedResult is Published inside a caller's transaction.
func PublishedResult(ctx context.Context, q event.Querier, key string) (*Result, error) {
	return published(ctx, q, key)
}

// ListRankings returns the stored qualification rankings in rank order.
func ListRankings(ctx context.Context, q event.Querier) ([]scoring.Ranking, error) {
	rows, err := q.QueryContext(ctx, `SELECT document FROM rankings ORDER BY rank`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rankings := []scoring.Ranking{}
	for rows.Next() {
		var document string
		if err := rows.Scan(&document); err != nil {
			return nil, err
		}
		var ranking scoring.Ranking
		if err := json.Unmarshal([]byte(document), &ranking); err != nil {
			return nil, err
		}
		rankings = append(rankings, ranking)
	}
	return rankings, rows.Err()
}

// normalize applies rules that follow from the cards. A playoff card belongs to
// the alliance: its teams all get the heaviest card any of them holds, and a red
// card or disqualification loses the match.
func normalize(match event.Match, teams [field.NumStations]int, doc scoring.Document) scoring.Document {
	doc.RedDisqualified, doc.BlueDisqualified = false, false
	if match.Type != field.MatchPlayoff {
		return doc
	}
	cards := maps.Clone(doc.Cards)
	if cards == nil {
		cards = map[string]scoring.Card{}
	}
	doc.RedDisqualified = shareCard(cards, teams[:3])
	doc.BlueDisqualified = shareCard(cards, teams[3:])
	doc.Cards = cards
	return doc
}

// cardWeights orders cards from lightest to heaviest.
var cardWeights = []scoring.Card{scoring.CardNone, scoring.CardYellow, scoring.CardRed, scoring.CardDQ}

// shareCard gives every team of an alliance its heaviest card, and reports
// whether that card disqualifies the alliance.
func shareCard(cards map[string]scoring.Card, teams []int) bool {
	heaviest := 0
	for _, team := range teams {
		heaviest = max(heaviest, slices.Index(cardWeights, cards[strconv.Itoa(team)]))
	}
	card := cardWeights[heaviest]
	if card == scoring.CardNone {
		return false
	}
	for _, team := range teams {
		if team != 0 {
			cards[strconv.Itoa(team)] = card
		}
	}
	return card == scoring.CardRed || card == scoring.CardDQ
}

// CarriedYellows lists the teams of a match that hold a yellow card from earlier
// matches of the same type. A red card counts too, since it also carries as a
// yellow. In playoffs a card belongs to the whole alliance, so every team of an
// alliance that holds one carries it. The match itself is excluded: a replay
// starts clean of its own earlier cards.
func (s *Service) CarriedYellows(ctx context.Context, current event.Match) (map[int]bool, error) {
	carried := map[int]bool{}
	if current.Type != field.MatchQualification && current.Type != field.MatchPlayoff {
		return carried, nil
	}
	matches, err := event.ListMatches(ctx, s.db, current.Type)
	if err != nil {
		return nil, err
	}
	teams := map[int]bool{}
	seeds := map[int]bool{}
	for _, match := range matches {
		if match.Key == current.Key {
			continue
		}
		result, err := published(ctx, s.db, match.Key)
		if err != nil {
			return nil, err
		}
		if result == nil {
			continue
		}
		for team, card := range result.Doc.Cards {
			if card != scoring.CardYellow && card != scoring.CardRed {
				continue
			}
			number, err := strconv.Atoi(team)
			if err != nil {
				return nil, fmt.Errorf("match %s: bad card key %q", match.Key, team)
			}
			if seed := seedOf(match, result.Teams, number); current.Type == field.MatchPlayoff && seed != 0 {
				seeds[seed] = true
			} else {
				teams[number] = true
			}
		}
	}
	for index, team := range current.Teams {
		if team == 0 {
			continue
		}
		seed := current.RedSeed
		if index >= 3 {
			seed = current.BlueSeed
		}
		if teams[team] || (current.Type == field.MatchPlayoff && seed != 0 && seeds[seed]) {
			carried[team] = true
		}
	}
	return carried, nil
}

// seedOf returns the playoff alliance a team played for in a match, or 0.
func seedOf(match event.Match, played [field.NumStations]int, team int) int {
	index := slices.Index(played[:], team)
	if index < 0 {
		index = slices.Index(match.Teams[:], team)
	}
	switch {
	case index < 0:
		return 0
	case index < 3:
		return match.RedSeed
	default:
		return match.BlueSeed
	}
}

// LoadRules returns how this event scores a match.
func LoadRules(ctx context.Context, q event.Querier) (scoring.Rules, error) {
	settings, err := event.GetSettings(ctx, q)
	if err != nil {
		return scoring.Rules{}, err
	}
	game, ok := games.Lookup(settings.SeasonID)
	if !ok {
		return scoring.Rules{}, fmt.Errorf("event uses unknown season %q", settings.SeasonID)
	}
	rules := scoring.Rules{
		Game:            game,
		Options:         settings.SeasonOptions,
		Timeline:        game.DefaultTimeline().WithSeconds(settings.PhaseSeconds),
		MinorFoulPoints: settings.MinorFoulPoints,
		MajorFoulPoints: settings.MajorFoulPoints,
	}
	if module, ok := game.(season.RuleModule); ok && settings.UseRuleModule {
		rules.RuleModule = module
	}
	return rules, nil
}

// recompute rebuilds everything derived from posted results of one type.
func recompute(ctx context.Context, tx *sql.Tx, t field.MatchType) error {
	rules, err := LoadRules(ctx, tx)
	if err != nil {
		return err
	}
	matches, err := event.ListMatches(ctx, tx, t)
	if err != nil {
		return err
	}
	var drawSeed int64
	if t == field.MatchPlayoff {
		if drawSeed, err = DrawSeed(ctx, tx); err != nil {
			return err
		}
	}
	var entries []scoring.TeamMatch
	outcomes := playoff.Results{}
	for _, match := range matches {
		result, err := published(ctx, tx, match.Key)
		if err != nil {
			return err
		}
		if result == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE matches SET winner = '', tiebreak_reason = '' WHERE match_key = ?`, match.Key); err != nil {
				return err
			}
			continue
		}
		totals, err := rules.Totals(result.Doc)
		if err != nil {
			return fmt.Errorf("match %s: %w", match.Key, err)
		}
		winner, reason := scoring.DetermineWinner(totals, PlayoffDraw(t, drawSeed, match.Key))
		if _, err := tx.ExecContext(ctx, `UPDATE matches SET winner = ?, tiebreak_reason = ? WHERE match_key = ?`,
			string(winner), reason, match.Key); err != nil {
			return err
		}
		switch t {
		case field.MatchQualification:
			entries = appendEntries(entries, *result, totals)
		case field.MatchPlayoff:
			outcomes[match.SetKey] = append(outcomes[match.SetKey], playoff.MatchOutcome{
				MatchNumber: match.SetMatch, Winner: playoff.Side(winner),
			})
		}
	}
	switch t {
	case field.MatchQualification:
		return storeRankings(ctx, tx, entries, rules)
	case field.MatchPlayoff:
		return applyBracket(ctx, tx, outcomes)
	}
	return nil
}

func appendEntries(entries []scoring.TeamMatch, result Result, totals scoring.MatchTotals) []scoring.TeamMatch {
	for i, team := range result.Teams {
		if team == 0 || result.Surrogates[i] {
			continue
		}
		own, opponent := totals.Red, totals.Blue
		if i >= 3 {
			own, opponent = totals.Blue, totals.Red
		}
		card := result.Doc.Cards[strconv.Itoa(team)]
		entries = append(entries, scoring.TeamMatch{
			Team: team, Own: own, Opponent: opponent,
			Disqualified: card == scoring.CardRed || card == scoring.CardDQ,
		})
	}
	return entries
}

func storeRankings(ctx context.Context, tx *sql.Tx, entries []scoring.TeamMatch, rules scoring.Rules) error {
	teams, err := event.ListTeams(ctx, tx)
	if err != nil {
		return err
	}
	numbers := make([]int, len(teams))
	for i, team := range teams {
		numbers[i] = team.Number
	}
	seed, err := DrawSeed(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM rankings`); err != nil {
		return err
	}
	for _, ranking := range scoring.ComputeRankings(entries, numbers, rules.Game.Info().RankingColumns, seed) {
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
func (s *Service) Rankings(ctx context.Context) ([]scoring.Ranking, error) {
	return ListRankings(ctx, s.db)
}
