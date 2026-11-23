package results

import (
	"context"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// ClearLevel deletes one level's schedule and everything played in it, as Cheesy
// Arena's clear data does: the matches with their results and score edits, and
// the planned breaks. Clearing qualifications also clears the rankings, and
// clearing playoffs also clears the alliances, the selection and the bracket.
// External sites are told to drop what they hold.
func (s *Service) ClearLevel(ctx context.Context, level field.MatchType) error {
	sections := []event.Section{event.SectionMatches}
	switch level {
	case field.MatchPractice:
	case field.MatchQualification:
		sections = append(sections, event.SectionRankings)
	case field.MatchPlayoff:
		sections = append(sections, event.SectionAlliances)
	default:
		return messages.Wrap(event.ErrInvalid, "results.invalid_level", "level", level)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Results and their edits go with their matches by ON DELETE CASCADE.
	if _, err := tx.ExecContext(ctx, `DELETE FROM matches WHERE match_type = ?`, level); err != nil {
		return err
	}
	if err := event.ClearPlannedBreaks(ctx, tx, level); err != nil {
		return err
	}
	var also []string
	switch level {
	case field.MatchQualification:
		also = []string{`DELETE FROM rankings`}
	case field.MatchPlayoff:
		also = []string{`DELETE FROM alliances`, `DELETE FROM alliance_selection`, `DELETE FROM playoff_bracket`}
	}
	for _, statement := range also {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := event.MarkChanged(ctx, tx, s.now(), "", sections...); err != nil {
		return err
	}
	return tx.Commit()
}
