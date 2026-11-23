package event

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/schedule"
)

// LevelActive reports whether a schedule is public and playable.
func LevelActive(ctx context.Context, querier Querier, matchType field.MatchType) (bool, error) {
	var active bool
	err := querier.QueryRowContext(ctx, `SELECT active FROM schedule_activation WHERE match_type=?`, matchType).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return active, err
}

// ActivateLevel publishes a nonempty schedule atomically.
func (store *Store) ActivateLevel(ctx context.Context, matchType field.MatchType) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE schedule_activation SET active=1 WHERE match_type=? AND EXISTS (SELECT 1 FROM matches WHERE match_type=?)`, matchType, matchType)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return messages.Wrap(ErrConflict, "schedule.generate_first")
	}
	if matchType != field.MatchPractice {
		if err := MarkChanged(ctx, tx, time.Now(), "", SectionMatches); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ActiveLevels returns activation state for the wizard.
func (store *Store) ActiveLevels(ctx context.Context) (map[field.MatchType]bool, error) {
	levels := map[field.MatchType]bool{}
	for _, level := range []field.MatchType{field.MatchPractice, field.MatchQualification, field.MatchPlayoff} {
		active, err := LevelActive(ctx, store.db, level)
		if err != nil {
			return nil, err
		}
		levels[level] = active
	}
	return levels, nil
}

// PublicMatches returns only matches whose level has been activated.
func (store *Store) PublicMatches(ctx context.Context, matchType field.MatchType) ([]Match, error) {
	levels, err := store.ActiveLevels(ctx)
	if err != nil {
		return nil, err
	}
	matches, err := store.Matches(ctx, matchType)
	if err != nil {
		return nil, err
	}
	visible := []Match{}
	for _, match := range matches {
		if levels[match.Type] {
			visible = append(visible, match)
		}
	}
	return visible, nil
}

// SaveLogo keeps both rendered variants in the event backup.
func (store *Store) SaveLogo(ctx context.Context, wide, square []byte) error {
	_, err := store.db.ExecContext(ctx, `INSERT INTO event_logo VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET wide=excluded.wide,square=excluded.square`, wide, square)
	return err
}

// DeleteLogo clears the uploaded logo.
func (store *Store) DeleteLogo(ctx context.Context) error {
	_, err := store.db.ExecContext(ctx, `DELETE FROM event_logo`)
	return err
}

// Logo returns a rendered PNG variant.
func (store *Store) Logo(ctx context.Context, variant string) ([]byte, error) {
	if variant != "wide" && variant != "square" {
		return nil, ErrNotFound
	}
	var data []byte
	err := store.db.QueryRowContext(ctx, `SELECT `+variant+` FROM event_logo WHERE id=1`).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return data, err
}

// ScheduleMetrics evaluates the stored schedule for the wizard after a reload.
func (store *Store) ScheduleMetrics(ctx context.Context, matchType field.MatchType) (schedule.Metrics, error) {
	matches, err := store.Matches(ctx, matchType)
	if err != nil {
		return schedule.Metrics{}, err
	}
	teams, err := store.Teams(ctx)
	if err != nil {
		return schedule.Metrics{}, err
	}
	settings, err := store.Settings(ctx)
	if err != nil {
		return schedule.Metrics{}, err
	}
	numbers := make([]int, len(teams))
	for index, team := range teams {
		numbers[index] = team.Number
	}
	scheduled := make([]schedule.Match, len(matches))
	for index, match := range matches {
		scheduled[index] = schedule.Match{Number: match.Number, Red: [3]int{match.Teams[0], match.Teams[1], match.Teams[2]}, Blue: [3]int{match.Teams[3], match.Teams[4], match.Teams[5]}, RedSurrogate: [3]bool{match.Surrogates[0], match.Surrogates[1], match.Surrogates[2]}, BlueSurrogate: [3]bool{match.Surrogates[3], match.Surrogates[4], match.Surrogates[5]}}
	}
	return schedule.Evaluate(scheduled, numbers, settings.TeamsPerAlliance), nil
}
