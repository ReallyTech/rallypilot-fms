package event

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/schedule"
)

// MaxBreakSeconds is the longest countdown, planned or started by hand.
const MaxBreakSeconds = 3600

// maxBreakLabelLength keeps the audience countdown text on one line.
const maxBreakLabelLength = 40

// shortestBlockGap is the smallest gap between schedule blocks that becomes a
// planned break; anything shorter is just slack in the schedule.
const shortestBlockGap = time.Minute

// DefaultBreakLabel is the audience text of a break with no other name.
const DefaultBreakLabel = "Break"

// PlannedBreak is a countdown planned to run before a match.
type PlannedBreak struct {
	ID             int64           `json:"id"`
	MatchType      field.MatchType `json:"matchType"`
	BeforeMatchKey string          `json:"beforeMatchKey"`
	Seconds        int             `json:"seconds"`
	Label          string          `json:"label"`
	// StartedAt is the Unix time the countdown began, or zero before it has.
	StartedAt int64 `json:"startedAt,omitempty"`
}

func checkBreak(seconds int, label string) (string, error) {
	if seconds < 1 || seconds > MaxBreakSeconds {
		return "", messages.Wrap(ErrInvalid, "break.invalid_length", "max", MaxBreakSeconds)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = DefaultBreakLabel
	}
	if len([]rune(label)) > maxBreakLabelLength {
		return "", messages.Wrap(ErrInvalid, "break.label_too_long", "max", maxBreakLabelLength)
	}
	return label, nil
}

// ListPlannedBreaks returns the planned breaks in play order.
func ListPlannedBreaks(ctx context.Context, q Querier) ([]PlannedBreak, error) {
	rows, err := q.QueryContext(ctx, `SELECT b.id, b.match_type, b.before_match_key, b.seconds, b.label, b.started_at
		FROM planned_breaks b JOIN matches m ON m.match_key = b.before_match_key
		ORDER BY CASE m.match_type WHEN 'practice' THEN 0 WHEN 'qualification' THEN 1 ELSE 2 END, m.number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	breaks := []PlannedBreak{}
	for rows.Next() {
		var b PlannedBreak
		if err := rows.Scan(&b.ID, &b.MatchType, &b.BeforeMatchKey, &b.Seconds, &b.Label, &b.StartedAt); err != nil {
			return nil, err
		}
		breaks = append(breaks, b)
	}
	return breaks, rows.Err()
}

// PlannedBreaks returns the planned breaks in play order.
func (s *Store) PlannedBreaks(ctx context.Context) ([]PlannedBreak, error) {
	return ListPlannedBreaks(ctx, s.db)
}

// AddPlannedBreak plans a break before a match, replacing one already planned there.
func (s *Store) AddPlannedBreak(ctx context.Context, beforeMatchKey string, seconds int, label string) (PlannedBreak, error) {
	label, err := checkBreak(seconds, label)
	if err != nil {
		return PlannedBreak{}, err
	}
	match, err := GetMatch(ctx, s.db, beforeMatchKey)
	if err != nil {
		return PlannedBreak{}, err
	}
	if err := insertPlannedBreak(ctx, s.db, match.Type, match.Key, seconds, label); err != nil {
		return PlannedBreak{}, err
	}
	var saved PlannedBreak
	err = s.db.QueryRowContext(ctx, `SELECT id, match_type, before_match_key, seconds, label, started_at
		FROM planned_breaks WHERE before_match_key = ?`, match.Key).
		Scan(&saved.ID, &saved.MatchType, &saved.BeforeMatchKey, &saved.Seconds, &saved.Label, &saved.StartedAt)
	return saved, err
}

func insertPlannedBreak(ctx context.Context, q Querier, matchType field.MatchType, beforeMatchKey string, seconds int, label string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO planned_breaks (match_type, before_match_key, seconds, label)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (before_match_key) DO UPDATE SET seconds = excluded.seconds, label = excluded.label, started_at = 0`,
		matchType, beforeMatchKey, seconds, label)
	return err
}

// RemovePlannedBreak deletes a planned break.
func (s *Store) RemovePlannedBreak(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM planned_breaks WHERE id = ?`, id)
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

// ClearPlannedBreaks removes the breaks of one match type, whose matches are about
// to be replaced.
func ClearPlannedBreaks(ctx context.Context, q Querier, matchType field.MatchType) error {
	_, err := q.ExecContext(ctx, `DELETE FROM planned_breaks WHERE match_type = ?`, matchType)
	return err
}

// ReplacePlannedBreaks stores the breaks of one match type in place of the old ones.
func ReplacePlannedBreaks(ctx context.Context, q Querier, matchType field.MatchType, breaks []PlannedBreak) error {
	if err := ClearPlannedBreaks(ctx, q, matchType); err != nil {
		return err
	}
	for _, b := range breaks {
		label, err := checkBreak(b.Seconds, b.Label)
		if err != nil {
			return err
		}
		if err := insertPlannedBreak(ctx, q, matchType, b.BeforeMatchKey, b.Seconds, label); err != nil {
			return err
		}
	}
	return nil
}

// TakePlannedBreak returns the break planned before a match and marks it started,
// so it runs once even if the match before it is replayed. It returns nil when no
// break is waiting there.
func TakePlannedBreak(ctx context.Context, q Querier, beforeMatchKey string, now time.Time) (*PlannedBreak, error) {
	var b PlannedBreak
	err := q.QueryRowContext(ctx, `SELECT id, match_type, before_match_key, seconds, label
		FROM planned_breaks WHERE before_match_key = ? AND started_at = 0`, beforeMatchKey).
		Scan(&b.ID, &b.MatchType, &b.BeforeMatchKey, &b.Seconds, &b.Label)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.StartedAt = now.Unix()
	if _, err := q.ExecContext(ctx, `UPDATE planned_breaks SET started_at = ? WHERE id = ?`, b.StartedAt, b.ID); err != nil {
		return nil, err
	}
	return &b, nil
}

// blockGapBreaks turns the gaps between schedule blocks, such as lunch, into breaks
// before the first match of the next block. Blocks past the last match add nothing.
func blockGapBreaks(t field.MatchType, matches []schedule.Match, blocks []schedule.Block) []PlannedBreak {
	var breaks []PlannedBreak
	first := 0
	for i := 0; i+1 < len(blocks); i++ {
		first += blocks[i].NumMatches
		if first >= len(matches) {
			break
		}
		blockEnd := blocks[i].Start.Add(time.Duration(blocks[i].NumMatches) * blocks[i].Spacing)
		gap := blocks[i+1].Start.Sub(blockEnd)
		if gap < shortestBlockGap {
			continue
		}
		key, _ := matchKeyFor(t, matches[first].Number)
		breaks = append(breaks, PlannedBreak{
			MatchType: t, BeforeMatchKey: key,
			Seconds: min(int(gap/time.Second), MaxBreakSeconds), Label: DefaultBreakLabel,
		})
	}
	return breaks
}
