package displays

import (
	"context"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"strconv"
)

// RankChange describes a team's qualification standing at publication time.
type RankChange struct {
	Team   int `json:"team"`
	Before int `json:"before"`
	After  int `json:"after"`
}

// RankChanges recomputes the two standings using the event's own ranking rules.
func (store Store) RankChanges(ctx context.Context, target *results.Result, rules scoring.Rules) ([]RankChange, error) {
	targetMatch, err := event.GetMatch(ctx, store.Database, target.MatchKey)
	if err != nil {
		return nil, err
	}
	if targetMatch.Type != field.MatchQualification {
		return []RankChange{}, nil
	}
	matches, err := event.ListMatches(ctx, store.Database, field.MatchQualification)
	if err != nil {
		return nil, err
	}
	teams, err := event.ListTeams(ctx, store.Database)
	if err != nil {
		return nil, err
	}
	numbers := []int{}
	for _, team := range teams {
		numbers = append(numbers, team.Number)
	}
	var seed int64
	if err = store.Database.QueryRowContext(ctx, "SELECT ranking_seed FROM event_settings WHERE id=1").Scan(&seed); err != nil {
		return nil, err
	}
	before := []scoring.TeamMatch{}
	after := []scoring.TeamMatch{}
	service := results.NewService(store.Database)
	for _, match := range matches {
		result, err := service.Official(ctx, match.Key)
		if err != nil {
			return nil, err
		}
		if result == nil || !result.Posted() || result.PostedAt > target.PostedAt {
			continue
		}
		totals, err := rules.Totals(result.Doc)
		if err != nil {
			return nil, err
		}
		for i, number := range result.Teams {
			if number == 0 || result.Surrogates[i] {
				continue
			}
			own, opponent := totals.Red, totals.Blue
			if i >= 3 {
				own, opponent = totals.Blue, totals.Red
			}
			card := result.Doc.Cards[strconv.Itoa(number)]
			entry := scoring.TeamMatch{Team: number, Own: own, Opponent: opponent, Disqualified: card == scoring.CardRed || card == scoring.CardDQ}
			after = append(after, entry)
			if result.MatchKey != target.MatchKey {
				before = append(before, entry)
			}
		}
	}
	previous := map[int]int{}
	for _, ranking := range scoring.ComputeRankings(before, numbers, rules.Game.Info().RankingColumns, seed) {
		previous[ranking.Team] = ranking.Rank
	}
	changes := []RankChange{}
	for _, ranking := range scoring.ComputeRankings(after, numbers, rules.Game.Info().RankingColumns, seed) {
		for _, number := range target.Teams {
			if number == ranking.Team {
				changes = append(changes, RankChange{Team: number, Before: previous[number], After: ranking.Rank})
				break
			}
		}
	}
	return changes, nil
}
