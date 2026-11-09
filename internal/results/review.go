package results

import (
	"context"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
)

// ReviewPlay includes a stored play and its evaluated score.
type ReviewPlay struct {
	Result
	Totals scoring.MatchTotals `json:"totals"`
}

// ReviewPlays returns all plays, including results not yet posted.
func (s *Service) ReviewPlays(ctx context.Context, key string) ([]ReviewPlay, error) {
	rules, err := LoadRules(ctx, s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+resultColumns+` FROM match_results WHERE match_key = ? ORDER BY play_number`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plays := []ReviewPlay{}
	for rows.Next() {
		result, err := scanResult(rows.Scan)
		if err != nil {
			return nil, err
		}
		totals, err := rules.Totals(result.Doc)
		if err != nil {
			return nil, err
		}
		plays = append(plays, ReviewPlay{Result: result, Totals: totals})
	}
	return plays, rows.Err()
}

// ReviewMatch summarizes the latest stored play of a scheduled match.
type ReviewMatch struct {
	event.Match
	PlayCount int         `json:"playCount"`
	Latest    *ReviewPlay `json:"latest,omitempty"`
}

// ReviewMatches lists the schedule with private result status for operators.
func (s *Service) ReviewMatches(ctx context.Context) ([]ReviewMatch, error) {
	matches, err := event.ListMatches(ctx, s.db, "")
	if err != nil {
		return nil, err
	}
	summaries := []ReviewMatch{}
	for _, match := range matches {
		plays, err := s.ReviewPlays(ctx, match.Key)
		if err != nil {
			return nil, err
		}
		summary := ReviewMatch{Match: match, PlayCount: len(plays)}
		if len(plays) > 0 {
			summary.Latest = &plays[len(plays)-1]
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}
