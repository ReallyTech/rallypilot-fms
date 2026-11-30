// Package schedule generates practice and qualification schedules by local search
// over a valid starting assignment, so hard constraints hold at every step.
package schedule

import (
	"context"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"math"
	"math/rand/v2"
	"slices"
	"time"
)

const (
	// maxTeamsPerAlliance is the size of a side on the field. A smaller alliance
	// leaves its later stations empty.
	maxTeamsPerAlliance = 3

	minIterations   = 20000
	maxIterations   = 400000
	iterationBudget = 100_000_000

	// turnaroundShare is the fraction of the best possible rest to protect.
	turnaroundShare = 0.7
	gapPenalty      = 20000.0

	firstMatchSurrogatePenalty = 200.0
	lastMatchSurrogatePenalty  = 100.0
	partnerRepeatPenalty       = 100.0
	opponentRepeatPenalty      = 25.0
	colorPenalty               = 30.0
	stationPenalty             = 5.0
	// neverMetPenalty is charged for each pair of teams that never share the field.
	// It outweighs a few back-to-back matches, which at twice a match's worth of
	// teams is the only way out of two groups that never meet.
	neverMetPenalty  = 6000.0
	startTemperature = 200.0
)

// Match is one scheduled match.
type Match struct {
	Number        int     `json:"number"`
	Red           [3]int  `json:"red"`
	Blue          [3]int  `json:"blue"`
	RedSurrogate  [3]bool `json:"red_surrogate"`
	BlueSurrogate [3]bool `json:"blue_surrogate"`
}

// Options controls schedule generation.
type Options struct {
	Teams          []int
	MatchesPerTeam int
	Seed           int64
	Iterations     int
	// TeamsPerAlliance is 1 to 3; zero means 3.
	TeamsPerAlliance int
}

// Metrics describes a schedule's quality.
type Metrics struct {
	MinTurnaround       int     `json:"min_turnaround"`
	AvgTurnaround       float64 `json:"avg_turnaround"`
	MaxPartnerRepeats   int     `json:"max_partner_repeats"`
	MaxOpponentRepeats  int     `json:"max_opponent_repeats"`
	MaxColorImbalance   int     `json:"max_color_imbalance"`
	MaxStationImbalance int     `json:"max_station_imbalance"`
	SurrogateSlots      int     `json:"surrogate_slots"`
	// BackToBack counts appearances straight after the team's previous match.
	BackToBack int `json:"back_to_back"`
	// NeverMetPairs counts pairs of teams that are never on the field together.
	NeverMetPairs int `json:"never_met_pairs"`
}

// NumMatches returns how many matches give every team its appearances.
func NumMatches(numTeams, matchesPerTeam, teamsPerAlliance int) int {
	slotsPerMatch := teamsPerAlliance * 2
	return (numTeams*matchesPerTeam + slotsPerMatch - 1) / slotsPerMatch
}

func teamIndex(teams []int, slotsPerMatch int) (map[int]int, error) {
	indexByTeam := make(map[int]int, len(teams))
	if len(teams) < slotsPerMatch {
		return nil, messages.Wrap(nil, "schedule.too_few_teams", "count", slotsPerMatch)
	}
	for index, team := range teams {
		if team <= 0 {
			return nil, messages.Wrap(nil, "schedule.non_positive_team", "team", team)
		}
		if _, duplicate := indexByTeam[team]; duplicate {
			return nil, messages.Wrap(nil, "schedule.duplicate_team", "team", team)
		}
		indexByTeam[team] = index
	}
	return indexByTeam, nil
}

func slots(match Match) [maxTeamsPerAlliance * 2]int {
	return [maxTeamsPerAlliance * 2]int{match.Red[0], match.Red[1], match.Red[2], match.Blue[0], match.Blue[1], match.Blue[2]}
}

func surrogateFlags(match Match) [maxTeamsPerAlliance * 2]bool {
	return [maxTeamsPerAlliance * 2]bool{
		match.RedSurrogate[0], match.RedSurrogate[1], match.RedSurrogate[2],
		match.BlueSurrogate[0], match.BlueSurrogate[1], match.BlueSurrogate[2],
	}
}

// Validate checks every hard constraint, so imported schedules are held to the
// same rules as generated ones.
func Validate(matches []Match, teams []int, matchesPerTeam, teamsPerAlliance int) error {
	if teamsPerAlliance < 1 || teamsPerAlliance > maxTeamsPerAlliance {
		return messages.Wrap(nil, "schedule.team_size", "max", maxTeamsPerAlliance)
	}
	slotsPerMatch := teamsPerAlliance * 2
	indexByTeam, err := teamIndex(teams, slotsPerMatch)
	if err != nil {
		return err
	}
	if matchesPerTeam < 1 {
		return messages.Wrap(nil, "schedule.matches_per_team")
	}
	if len(matches) != NumMatches(len(teams), matchesPerTeam, teamsPerAlliance) {
		return messages.Wrap(nil, "schedule.match_count")
	}
	counted := make([]int, len(teams))
	surrogateAppearances := make([]int, len(teams))
	totalSurrogates := 0
	for position, match := range matches {
		if match.Number != position+1 {
			return messages.Wrap(nil, "schedule.match_sequence", "match", position+1)
		}
		flags := surrogateFlags(match)
		seen := map[int]bool{}
		for slot, team := range slots(match) {
			if slot%maxTeamsPerAlliance >= teamsPerAlliance {
				if team != 0 || flags[slot] {
					return messages.Wrap(nil, "schedule.alliance_too_big", "match", position+1)
				}
				continue
			}
			index, known := indexByTeam[team]
			if !known {
				return messages.Wrap(nil, "schedule.unknown_team", "match", position+1, "team", team)
			}
			if seen[team] {
				return messages.Wrap(nil, "schedule.team_twice_in_match", "match", position+1)
			}
			seen[team] = true
			if flags[slot] {
				surrogateAppearances[index]++
				totalSurrogates++
			} else {
				counted[index]++
			}
		}
	}
	for index, team := range teams {
		if counted[index] != matchesPerTeam || surrogateAppearances[index] > 1 {
			return messages.Wrap(nil, "schedule.appearances", "team", team)
		}
	}
	if totalSurrogates != len(matches)*slotsPerMatch-len(teams)*matchesPerTeam {
		return messages.Wrap(nil, "schedule.surrogate_count")
	}
	return nil
}

// Evaluate measures a schedule's quality.
func Evaluate(matches []Match, teams []int, teamsPerAlliance int) Metrics {
	var metrics Metrics
	indexByTeam := map[int]int{}
	for index, team := range teams {
		indexByTeam[team] = index
	}
	numTeams := len(teams)
	lastMatch := make([]int, numTeams)
	colorBalance := make([]int, numTeams)
	stationCounts := make([][maxTeamsPerAlliance]int, numTeams)
	partnerCounts := make([]int, numTeams*numTeams)
	opponentCounts := make([]int, numTeams*numTeams)
	numGaps, totalGap := 0, 0
	for _, match := range matches {
		teamSlots, flags := slots(match), surrogateFlags(match)
		for slot, team := range teamSlots {
			index, known := indexByTeam[team]
			if !known {
				continue
			}
			if lastMatch[index] > 0 {
				gap := match.Number - lastMatch[index]
				if numGaps == 0 || gap < metrics.MinTurnaround {
					metrics.MinTurnaround = gap
				}
				if gap == 1 {
					metrics.BackToBack++
				}
				totalGap += gap
				numGaps++
			}
			lastMatch[index] = match.Number
			if slot < maxTeamsPerAlliance {
				colorBalance[index]++
			} else {
				colorBalance[index]--
			}
			stationCounts[index][slot%maxTeamsPerAlliance]++
			if flags[slot] {
				metrics.SurrogateSlots++
			}
			for otherSlot := slot + 1; otherSlot < len(teamSlots); otherSlot++ {
				otherIndex, known := indexByTeam[teamSlots[otherSlot]]
				if !known {
					continue
				}
				pair := pairKey(index, otherIndex, numTeams)
				if slot/maxTeamsPerAlliance == otherSlot/maxTeamsPerAlliance {
					partnerCounts[pair]++
					metrics.MaxPartnerRepeats = max(metrics.MaxPartnerRepeats, partnerCounts[pair]-1)
				} else {
					opponentCounts[pair]++
					metrics.MaxOpponentRepeats = max(metrics.MaxOpponentRepeats, opponentCounts[pair]-1)
				}
			}
		}
	}
	if numGaps > 0 {
		metrics.AvgTurnaround = float64(totalGap) / float64(numGaps)
	}
	for first := range numTeams {
		for second := first + 1; second < numTeams; second++ {
			pair := pairKey(first, second, numTeams)
			if partnerCounts[pair] == 0 && opponentCounts[pair] == 0 {
				metrics.NeverMetPairs++
			}
		}
	}
	for index, balance := range colorBalance {
		metrics.MaxColorImbalance = max(metrics.MaxColorImbalance, abs(balance))
		counts := stationCounts[index][:teamsPerAlliance]
		metrics.MaxStationImbalance = max(metrics.MaxStationImbalance, slices.Max(counts)-slices.Min(counts))
	}
	return metrics
}

// pairKey gives two teams one index in a flat table, whichever order they come.
func pairKey(first, second, numTeams int) int {
	if first > second {
		first, second = second, first
	}
	return first*numTeams + second
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// targetTurnaround is the rest worth protecting. A team could at best play every
// n/slots matches, but holding everyone to that leaves no freedom for anything else.
func targetTurnaround(numTeams, slotsPerMatch int) float64 {
	return max(2, math.Floor(float64(numTeams)/float64(slotsPerMatch)*turnaroundShare))
}

// Generate searches for a good schedule. Each slot holds one appearance of a team
// and swaps only exchange whole appearances, so every team keeps its count and its
// surrogate flag, and the hard constraints hold at every step.
func Generate(ctx context.Context, opts Options) ([]Match, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slotsPerAlliance := opts.TeamsPerAlliance
	if slotsPerAlliance == 0 {
		slotsPerAlliance = maxTeamsPerAlliance
	}
	if slotsPerAlliance < 1 || slotsPerAlliance > maxTeamsPerAlliance {
		return nil, messages.Wrap(nil, "schedule.team_size", "max", maxTeamsPerAlliance)
	}
	slotsPerMatch := slotsPerAlliance * 2
	if _, err := teamIndex(opts.Teams, slotsPerMatch); err != nil {
		return nil, err
	}
	if opts.MatchesPerTeam < 1 || opts.Iterations < 0 {
		return nil, messages.Wrap(nil, "schedule.search_options")
	}
	numTeams := len(opts.Teams)
	rng := rand.New(rand.NewPCG(uint64(opts.Seed), uint64(opts.Seed)^0x9e3779b97f4a7c15))
	shuffled := rng.Perm(numTeams)
	numSlots := NumMatches(numTeams, opts.MatchesPerTeam, slotsPerAlliance) * slotsPerMatch
	slotTeam := make([]int, numSlots)
	for slot := range slotTeam {
		slotTeam[slot] = shuffled[slot%numTeams]
	}
	// The trailing appearances are the extras, one each for distinct teams.
	numSurrogates := numSlots - numTeams*opts.MatchesPerTeam
	slotSurrogate := make([]bool, numSlots)
	for slot := numSlots - numSurrogates; slot < numSlots; slot++ {
		slotSurrogate[slot] = true
	}

	lastMatch := make([]int, numTeams)
	colorBalance := make([]int, numTeams)
	stationCounts := make([][maxTeamsPerAlliance]int, numTeams)
	partnerCounts := make([]int, numTeams*numTeams)
	opponentCounts := make([]int, numTeams*numTeams)
	target := targetTurnaround(numTeams, slotsPerMatch)
	scoreSchedule := func() float64 {
		clear(lastMatch)
		clear(colorBalance)
		clear(stationCounts)
		clear(partnerCounts)
		clear(opponentCounts)
		cost := 0.0
		for slot, team := range slotTeam {
			matchNumber := slot/slotsPerMatch + 1
			if lastMatch[team] > 0 {
				// Only gaps below the target are expensive. Rewarding every extra match
				// of rest would freeze the search in its evenly rotating start, where
				// any swap shortens some gap and partners can never be mixed.
				if gap := float64(matchNumber - lastMatch[team]); gap < target {
					shortfall := target - gap
					cost += gapPenalty * shortfall * shortfall
				}
			} else if slotSurrogate[slot] {
				cost += firstMatchSurrogatePenalty
			}
			lastMatch[team] = matchNumber
			if slotSurrogate[slot] && matchNumber == numSlots/slotsPerMatch {
				cost += lastMatchSurrogatePenalty
			}
			positionInMatch := slot % slotsPerMatch
			if positionInMatch < slotsPerAlliance {
				colorBalance[team]++
			} else {
				colorBalance[team]--
			}
			stationCounts[team][slot%slotsPerAlliance]++
			for otherSlot := slot + 1; otherSlot < matchNumber*slotsPerMatch; otherSlot++ {
				pair := pairKey(team, slotTeam[otherSlot], numTeams)
				if positionInMatch/slotsPerAlliance == (otherSlot%slotsPerMatch)/slotsPerAlliance {
					cost += float64(partnerCounts[pair]) * partnerRepeatPenalty
					partnerCounts[pair]++
				} else {
					cost += float64(opponentCounts[pair]) * opponentRepeatPenalty
					opponentCounts[pair]++
				}
			}
		}
		for first := range numTeams {
			for second := first + 1; second < numTeams; second++ {
				pair := pairKey(first, second, numTeams)
				if partnerCounts[pair] == 0 && opponentCounts[pair] == 0 {
					cost += neverMetPenalty
				}
			}
		}
		for team, balance := range colorBalance {
			cost += float64(balance*balance) * colorPenalty
			counts := stationCounts[team]
			cost += float64(counts[0]*counts[0]+counts[1]*counts[1]+counts[2]*counts[2]) * stationPenalty
		}
		return cost
	}

	currentCost := scoreSchedule()
	bestCost := currentCost
	bestTeams := append([]int(nil), slotTeam...)
	bestSurrogates := append([]bool(nil), slotSurrogate...)
	iterations := opts.Iterations
	if iterations == 0 {
		// Each iteration rescores every slot, so this holds the run near two seconds
		// at any event size.
		iterations = min(max(minIterations, iterationBudget/numSlots), maxIterations)
	}
	for iteration := 0; iteration < iterations; iteration++ {
		if iteration%128 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		slotA, slotB := rng.IntN(numSlots), rng.IntN(numSlots)
		if iteration%2 == 0 {
			// Half the moves rearrange one match, which keeps turnaround intact.
			slotB = slotA/slotsPerMatch*slotsPerMatch + rng.IntN(slotsPerMatch)
		}
		if slotTeam[slotA] == slotTeam[slotB] {
			continue
		}
		if !swapAllowed(slotTeam, slotA, slotB, slotsPerMatch) {
			continue
		}
		slotTeam[slotA], slotTeam[slotB] = slotTeam[slotB], slotTeam[slotA]
		slotSurrogate[slotA], slotSurrogate[slotB] = slotSurrogate[slotB], slotSurrogate[slotA]
		nextCost := scoreSchedule()
		temperature := startTemperature*(1-float64(iteration)/float64(iterations)) + 1
		if nextCost <= currentCost || rng.Float64() < math.Exp((currentCost-nextCost)/temperature) {
			currentCost = nextCost
			if currentCost < bestCost {
				bestCost = currentCost
				copy(bestTeams, slotTeam)
				copy(bestSurrogates, slotSurrogate)
			}
		} else {
			slotTeam[slotA], slotTeam[slotB] = slotTeam[slotB], slotTeam[slotA]
			slotSurrogate[slotA], slotSurrogate[slotB] = slotSurrogate[slotB], slotSurrogate[slotA]
		}
	}

	result := make([]Match, numSlots/slotsPerMatch)
	for slot, team := range bestTeams {
		match := &result[slot/slotsPerMatch]
		match.Number = slot/slotsPerMatch + 1
		station := slot % slotsPerAlliance
		if slot%slotsPerMatch < slotsPerAlliance {
			match.Red[station] = opts.Teams[team]
			match.RedSurrogate[station] = bestSurrogates[slot]
		} else {
			match.Blue[station] = opts.Teams[team]
			match.BlueSurrogate[station] = bestSurrogates[slot]
		}
	}
	return result, nil
}

// swapAllowed refuses a swap that would put a team in the same match twice.
func swapAllowed(slotTeam []int, slotA, slotB, slotsPerMatch int) bool {
	matchA, matchB := slotA/slotsPerMatch, slotB/slotsPerMatch
	if matchA == matchB {
		return true
	}
	for position := range slotsPerMatch {
		if slotTeam[matchA*slotsPerMatch+position] == slotTeam[slotB] ||
			slotTeam[matchB*slotsPerMatch+position] == slotTeam[slotA] {
			return false
		}
	}
	return true
}

// Block is a run of evenly spaced matches.
type Block struct {
	Start      time.Time
	NumMatches int
	Spacing    time.Duration
}

// AssignTimes gives each match a start time, filling the blocks in order.
func AssignTimes(numMatches int, blocks []Block) ([]time.Time, error) {
	if numMatches < 0 {
		return nil, messages.Wrap(nil, "schedule.negative_matches")
	}
	times := make([]time.Time, 0, numMatches)
	var previousEnd time.Time
	for number, block := range blocks {
		if block.NumMatches <= 0 || block.Spacing <= 0 {
			return nil, messages.Wrap(nil, "schedule.block_invalid", "block", number+1)
		}
		if number > 0 && block.Start.Before(previousEnd) {
			return nil, messages.Wrap(nil, "schedule.block_overlap", "block", number+1)
		}
		previousEnd = block.Start.Add(time.Duration(block.NumMatches) * block.Spacing)
		for position := 0; position < block.NumMatches && len(times) < numMatches; position++ {
			times = append(times, block.Start.Add(time.Duration(position)*block.Spacing))
		}
	}
	if len(times) < numMatches {
		return nil, messages.Wrap(nil, "schedule.block_capacity")
	}
	return times, nil
}
