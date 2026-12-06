package scoring

import (
	"encoding/binary"
	"encoding/json"
	"hash/fnv"
	"sort"

	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// Rules is everything needed to score a match at this event.
type Rules struct {
	Game            season.Game
	Options         json.RawMessage
	Timeline        season.Timeline
	MinorFoulPoints int
	MajorFoulPoints int
	// RuleModule is nil unless the game has one and the event uses it.
	RuleModule season.RuleModule
	// AllianceCards is set for playoff matches, where a red card or disqualification
	// on any team loses the match for the whole alliance.
	AllianceCards bool
}

// AllianceTotals is an alliance's final numbers in a match.
type AllianceTotals struct {
	MatchPoints   int  `json:"matchPoints"`
	FoulPoints    int  `json:"foulPoints"`
	Score         int  `json:"score"`
	BonusRP       int  `json:"bonusRP"`
	RankingPoints int  `json:"rankingPoints"`
	Disqualified  bool `json:"disqualified"`
	NoBonusRP     bool `json:"noBonusRP"`
	// OpponentMajorFoulPoints is the first playoff tiebreak.
	OpponentMajorFoulPoints int               `json:"opponentMajorFoulPoints"`
	RankingValues           []int             `json:"rankingValues"`
	Tiebreaks               []season.Tiebreak `json:"tiebreaks"`
	Details                 map[string]any    `json:"details"`
}

// MatchTotals is both alliances' final numbers.
type MatchTotals struct {
	Red  AllianceTotals `json:"red"`
	Blue AllianceTotals `json:"blue"`
}

// Totals scores a stored document.
func (r Rules) Totals(doc Document) (MatchTotals, error) {
	score, err := r.Game.LoadScore(r.Options, doc.Season)
	if err != nil {
		return MatchTotals{}, err
	}
	return r.totalsOf(score, doc.Fouls, doc.FoulList, doc.RedDisqualified, doc.BlueDisqualified), nil
}

// Breakdown returns one alliance's score in the upload format.
func (r Rules) Breakdown(doc Document, alliance Alliance, includeRP bool) (map[string]any, error) {
	score, err := r.Game.LoadScore(r.Options, doc.Season)
	if err != nil {
		return nil, err
	}
	totals := r.totalsOf(score, doc.Fouls, doc.FoulList, doc.RedDisqualified, doc.BlueDisqualified)
	own, fouls := totals.Red, doc.Fouls.Red
	if alliance == Blue {
		own, fouls = totals.Blue, doc.Fouls.Blue
	}
	return score.Breakdown(alliance, season.Totals{
		MatchPoints:   own.MatchPoints,
		FoulPoints:    own.FoulPoints,
		Score:         own.Score,
		RankingPoints: own.RankingPoints,
		MinorFouls:    fouls.Minor,
		MajorFouls:    fouls.Major,
		NoBonusRP:     own.NoBonusRP,
		Disqualified:  own.Disqualified,
	}, includeRP), nil
}

func (r Rules) totalsOf(score season.Score, fouls Fouls, calls []Foul, redDQ, blueDQ bool) MatchTotals {
	redInput := season.SideInput{Disqualified: redDQ}
	blueInput := season.SideInput{Disqualified: blueDQ}
	if r.RuleModule != nil {
		for _, call := range calls {
			if !r.RuleModule.RuleEffect(call.Rule).NoBonusRP {
				continue
			}
			if call.Alliance == Red {
				redInput.NoBonusRP = true
			} else if call.Alliance == Blue {
				blueInput.NoBonusRP = true
			}
		}
	}
	evaluation := score.Evaluate(redInput, blueInput)
	red := r.allianceTotals(evaluation.Red, redInput, fouls.Blue)
	blue := r.allianceTotals(evaluation.Blue, blueInput, fouls.Red)
	red.RankingPoints = red.BonusRP + resultRP(red.Score, blue.Score, evaluation)
	blue.RankingPoints = blue.BonusRP + resultRP(blue.Score, red.Score, evaluation)
	return MatchTotals{Red: red, Blue: blue}
}

func (r Rules) allianceTotals(result season.SideResult, input season.SideInput, opponentFouls AllianceFouls) AllianceTotals {
	totals := AllianceTotals{
		MatchPoints:   result.MatchPoints,
		BonusRP:       result.BonusRP,
		Disqualified:  input.Disqualified,
		NoBonusRP:     input.NoBonusRP,
		RankingValues: result.RankingValues,
		Tiebreaks:     result.Tiebreaks,
		Details:       result.Details,
	}
	if input.Disqualified {
		return totals
	}
	totals.OpponentMajorFoulPoints = opponentFouls.Major * r.MajorFoulPoints
	totals.FoulPoints = opponentFouls.Minor*r.MinorFoulPoints + totals.OpponentMajorFoulPoints
	totals.Score = totals.MatchPoints + totals.FoulPoints
	return totals
}

func resultRP(own, opponent int, evaluation season.Evaluation) int {
	switch {
	case own > opponent:
		return evaluation.WinRP
	case own == opponent:
		return evaluation.TieRP
	}
	return 0
}

// Winner names the side that won a match, or a tie.
type Winner string

const (
	WinnerRed  Winner = "red"
	WinnerBlue Winner = "blue"
	WinnerTie  Winner = "tie"
)

const (
	reasonMajorFouls = "major_fouls"
	// ReasonRandomDraw is the last playoff tiebreak, after every scored one.
	ReasonRandomDraw = "random_draw"
)

// PlayoffDraw identifies a playoff match for its last tiebreak, a random draw
// that is fixed for the event, so scoring a result again never changes it.
type PlayoffDraw struct {
	Seed     int64
	MatchKey string
}

// redWins draws the side that wins a playoff tie nothing else breaks.
func (d PlayoffDraw) redWins() bool {
	hash := fnv.New64a()
	var seed [8]byte
	binary.LittleEndian.PutUint64(seed[:], uint64(d.Seed))
	_, _ = hash.Write(seed[:])
	_, _ = hash.Write([]byte(d.MatchKey))
	return hash.Sum64()%2 == 0
}

// DetermineWinner decides a match. A qualification match, given no draw, can
// tie. A playoff match breaks a score tie in the order listed and names the
// reason; the draw decides when nothing scored does, so a playoff never ties.
func DetermineWinner(totals MatchTotals, draw *PlayoffDraw) (Winner, string) {
	red, blue := totals.Red, totals.Blue
	if red.Disqualified != blue.Disqualified {
		if red.Disqualified {
			return WinnerBlue, ""
		}
		return WinnerRed, ""
	}
	if red.Score != blue.Score {
		if red.Score > blue.Score {
			return WinnerRed, ""
		}
		return WinnerBlue, ""
	}
	if draw == nil {
		return WinnerTie, ""
	}
	if red.OpponentMajorFoulPoints != blue.OpponentMajorFoulPoints {
		if red.OpponentMajorFoulPoints > blue.OpponentMajorFoulPoints {
			return WinnerRed, reasonMajorFouls
		}
		return WinnerBlue, reasonMajorFouls
	}
	for i := range min(len(red.Tiebreaks), len(blue.Tiebreaks)) {
		redBreak, blueBreak := red.Tiebreaks[i], blue.Tiebreaks[i]
		if redBreak.Value > blueBreak.Value {
			return WinnerRed, redBreak.Reason
		}
		if redBreak.Value < blueBreak.Value {
			return WinnerBlue, redBreak.Reason
		}
	}
	if draw.redWins() {
		return WinnerRed, ReasonRandomDraw
	}
	return WinnerBlue, ReasonRandomDraw
}

// TeamMatch is one counted appearance of a team in a qualification match.
type TeamMatch struct {
	Team          int
	Own, Opponent AllianceTotals
	Disqualified  bool
}

// Ranking is a team's standing.
type Ranking struct {
	Rank              int     `json:"rank"`
	Team              int     `json:"team"`
	Played            int     `json:"played"`
	RankingPoints     int     `json:"rankingPoints"`
	RankingScore      float64 `json:"rankingScore"`
	Wins              int     `json:"wins"`
	Losses            int     `json:"losses"`
	Ties              int     `json:"ties"`
	Disqualifications int     `json:"disqualifications"`
	// Sums line up with the game's ranking columns, Averages are keyed by them.
	Sums     []int              `json:"sums"`
	Averages map[string]float64 `json:"averages"`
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

// ComputeRankings ranks teams by ranking score, then each column's average.
func ComputeRankings(entries []TeamMatch, teams []int, columns []season.RankingColumn, seed int64) []Ranking {
	byTeam := make(map[int]*Ranking)
	blank := func(team int) *Ranking {
		ranking := &Ranking{Team: team, Sums: make([]int, len(columns)), Averages: make(map[string]float64, len(columns))}
		byTeam[team] = ranking
		return ranking
	}
	for _, team := range teams {
		blank(team)
	}
	for _, entry := range entries {
		ranking := byTeam[entry.Team]
		if ranking == nil {
			ranking = blank(entry.Team)
		}
		ranking.Played++
		if entry.Disqualified {
			ranking.Disqualifications++
			continue
		}
		ranking.RankingPoints += entry.Own.RankingPoints
		for i := range min(len(columns), len(entry.Own.RankingValues)) {
			ranking.Sums[i] += entry.Own.RankingValues[i]
		}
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
		for i, column := range columns {
			ranking.Averages[column.Key] = 0
			if ranking.Played > 0 {
				ranking.Averages[column.Key] = float64(ranking.Sums[i]) / float64(ranking.Played)
			}
		}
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
			leftValues := append([]int{left.RankingPoints}, left.Sums...)
			rightValues := append([]int{right.RankingPoints}, right.Sums...)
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
