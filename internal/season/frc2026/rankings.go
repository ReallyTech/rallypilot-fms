package frc2026

import (
	"encoding/binary"
	"hash/fnv"
	"sort"
)

// TeamMatch is one counted appearance of a team in a qualification match.
type TeamMatch struct {
	Team          int
	Own, Opponent Summary
	Disqualified  bool
}

// Ranking is a team's standing.
type Ranking struct {
	Rank              int     `json:"rank"`
	Team              int     `json:"team"`
	Played            int     `json:"played"`
	RankingPoints     int     `json:"rankingPoints"`
	MatchPoints       int     `json:"matchPoints"`
	AutoFuelPoints    int     `json:"autoFuelPoints"`
	TowerPoints       int     `json:"towerPoints"`
	Wins              int     `json:"wins"`
	Losses            int     `json:"losses"`
	Ties              int     `json:"ties"`
	Disqualifications int     `json:"disqualifications"`
	RankingScore      float64 `json:"rankingScore"`
}

// rankingTiebreak is the last-resort order: arbitrary, but fixed for the event so
// recalculating never reshuffles tied teams.
func rankingTiebreak(seed int64, team int) uint64 {
	var input [16]byte
	binary.LittleEndian.PutUint64(input[:8], uint64(seed))
	binary.LittleEndian.PutUint64(input[8:], uint64(team))
	hash := fnv.New64a()
	_, _ = hash.Write(input[:])
	return hash.Sum64()
}

// ComputeRankings ranks teams by per-match averages.
func ComputeRankings(entries []TeamMatch, teams []int, th Thresholds, seed int64) []Ranking {
	byTeam := make(map[int]*Ranking)
	for _, team := range teams {
		byTeam[team] = &Ranking{Team: team}
	}
	for _, entry := range entries {
		ranking := byTeam[entry.Team]
		if ranking == nil {
			ranking = &Ranking{Team: entry.Team}
			byTeam[entry.Team] = ranking
		}
		ranking.Played++
		if entry.Disqualified {
			ranking.Disqualifications++
			continue
		}
		ranking.RankingPoints += MatchRP(entry.Own, entry.Opponent, th)
		ranking.MatchPoints += entry.Own.MatchPoints
		ranking.AutoFuelPoints += entry.Own.AutoFuelPoints
		ranking.TowerPoints += entry.Own.AutoTowerPoints + entry.Own.TeleopTowerPoints
		switch {
		case entry.Own.Score > entry.Opponent.Score:
			ranking.Wins++
		case entry.Own.Score < entry.Opponent.Score:
			ranking.Losses++
		default:
			ranking.Ties++
		}
	}
	rankings := make([]Ranking, 0, len(byTeam))
	for _, ranking := range byTeam {
		if ranking.Played > 0 {
			ranking.RankingScore = float64(ranking.RankingPoints) / float64(ranking.Played)
		}
		rankings = append(rankings, *ranking)
	}
	sort.Slice(rankings, func(i, j int) bool {
		left, right := rankings[i], rankings[j]
		if (left.Played == 0) != (right.Played == 0) {
			return left.Played > 0
		}
		if left.Played > 0 {
			leftValues := []int{left.RankingPoints, left.MatchPoints, left.AutoFuelPoints, left.TowerPoints}
			rightValues := []int{right.RankingPoints, right.MatchPoints, right.AutoFuelPoints, right.TowerPoints}
			for k := range leftValues {
				// Cross-multiplying compares averages exactly, with no rounding.
				leftScaled := int64(leftValues[k]) * int64(right.Played)
				rightScaled := int64(rightValues[k]) * int64(left.Played)
				if leftScaled != rightScaled {
					return leftScaled > rightScaled
				}
			}
		}
		leftTie, rightTie := rankingTiebreak(seed, left.Team), rankingTiebreak(seed, right.Team)
		if leftTie != rightTie {
			return leftTie < rightTie
		}
		return left.Team < right.Team
	})
	for i := range rankings {
		rankings[i].Rank = i + 1
	}
	return rankings
}

// RankingValues is the per-match averages shown beside a ranking.
func RankingValues(ranking Ranking) map[string]float64 {
	values := map[string]float64{"average_match_points": 0, "average_auto_fuel": 0, "average_tower": 0}
	if ranking.Played > 0 {
		played := float64(ranking.Played)
		values["average_match_points"] = float64(ranking.MatchPoints) / played
		values["average_auto_fuel"] = float64(ranking.AutoFuelPoints) / played
		values["average_tower"] = float64(ranking.TowerPoints) / played
	}
	return values
}
