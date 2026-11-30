// Package playoff generates elimination brackets for 2 to 16 alliances and works
// out who plays where from results. Every bracket comes from one 16-alliance
// template per format, with missing seeds pruned as byes.
package playoff

import (
	"fmt"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"sort"
	"strings"
)

// Format is an elimination style.
type Format string

const (
	FormatSingle Format = "single_elimination"
	FormatDouble Format = "double_elimination"
)

// Lane is the part of the bracket a contest belongs to.
type Lane string

const (
	LaneUpper Lane = "upper"
	LaneLower Lane = "lower"
	LaneFinal Lane = "final"
)

// SourceKind says where a contest's alliance comes from.
type SourceKind string

const (
	SourceSeed   SourceKind = "seed"
	SourceWinner SourceKind = "winner"
	SourceLoser  SourceKind = "loser"
)

// Source is where one side of a contest comes from.
type Source struct {
	Kind   SourceKind `json:"kind"`
	Seed   int        `json:"seed,omitempty"`
	SetKey string     `json:"setKey,omitempty"`
}

// Contest is one pairing of alliances, played over one or more matches.
type Contest struct {
	SetKey         string `json:"setKey"`
	Label          string `json:"label"`
	Round          int    `json:"round"`
	Lane           Lane   `json:"lane"`
	WinsRequired   int    `json:"winsRequired"`
	MaxMatchNumber int    `json:"maxMatchNumber"`
	SourceA        Source `json:"sourceA"`
	SourceB        Source `json:"sourceB"`
}

// Bracket is a playable tournament, marshalled in Scoreboard's definition format.
type Bracket struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	MaxAlliances   int       `json:"maxAlliances"`
	TBAPlayoffType *int      `json:"tbaPlayoffType"`
	Contests       []Contest `json:"contests"`
}

func seedSource(seed int) Source    { return Source{Kind: SourceSeed, Seed: seed} }
func winnerOf(setKey string) Source { return Source{Kind: SourceWinner, SetKey: setKey} }
func loserOf(setKey string) Source  { return Source{Kind: SourceLoser, SetKey: setKey} }

// template returns the full 16-alliance bracket in play order. Double elimination
// uses working keys U (upper) and L (lower) that pruning replaces.
func template(format Format) []Contest {
	var contests []Contest
	add := func(setKey string, lane Lane, sourceA, sourceB Source) {
		winsRequired, maxMatches := 1, 1
		if format == FormatSingle {
			winsRequired, maxMatches = 2, 3
		}
		label := strings.ToUpper(setKey)
		// A playoff match never ties (its last tiebreak is a draw), so a best of
		// three needs no spare matches.
		if lane == LaneFinal {
			winsRequired, maxMatches = 2, 3
			label = "Final"
		}
		contests = append(contests, Contest{
			SetKey: setKey, Label: label, Lane: lane,
			WinsRequired: winsRequired, MaxMatchNumber: maxMatches,
			SourceA: sourceA, SourceB: sourceB,
		})
	}
	firstRound := [][2]int{{1, 16}, {8, 9}, {4, 13}, {5, 12}, {2, 15}, {7, 10}, {3, 14}, {6, 11}}
	if format == FormatSingle {
		for i, pair := range firstRound {
			add(fmt.Sprintf("ef%d", i+1), LaneUpper, seedSource(pair[0]), seedSource(pair[1]))
		}
		for i := 1; i <= 4; i++ {
			add(fmt.Sprintf("qf%d", i), LaneUpper, winnerOf(fmt.Sprintf("ef%d", 2*i-1)), winnerOf(fmt.Sprintf("ef%d", 2*i)))
		}
		for i := 1; i <= 2; i++ {
			add(fmt.Sprintf("sf%d", i), LaneUpper, winnerOf(fmt.Sprintf("qf%d", 2*i-1)), winnerOf(fmt.Sprintf("qf%d", 2*i)))
		}
		add("f1", LaneFinal, winnerOf("sf1"), winnerOf("sf2"))
		return contests
	}
	for i, pair := range firstRound {
		add(fmt.Sprintf("U%d", i+1), LaneUpper, seedSource(pair[0]), seedSource(pair[1]))
	}
	for i := 1; i <= 4; i++ {
		add(fmt.Sprintf("L%d", i), LaneLower, loserOf(fmt.Sprintf("U%d", 2*i-1)), loserOf(fmt.Sprintf("U%d", 2*i)))
	}
	for i := 1; i <= 4; i++ {
		add(fmt.Sprintf("U%d", i+8), LaneUpper, winnerOf(fmt.Sprintf("U%d", 2*i-1)), winnerOf(fmt.Sprintf("U%d", 2*i)))
	}
	// Crossing the feeders keeps alliances from immediately replaying each other.
	for i, feeder := range []int{2, 1, 4, 3} {
		add(fmt.Sprintf("L%d", i+5), LaneLower, loserOf(fmt.Sprintf("U%d", i+9)), winnerOf(fmt.Sprintf("L%d", feeder)))
	}
	add("L9", LaneLower, winnerOf("L5"), winnerOf("L6"))
	add("L10", LaneLower, winnerOf("L7"), winnerOf("L8"))
	add("U13", LaneUpper, winnerOf("U9"), winnerOf("U10"))
	add("U14", LaneUpper, winnerOf("U11"), winnerOf("U12"))
	add("L11", LaneLower, loserOf("U13"), winnerOf("L10"))
	add("L12", LaneLower, loserOf("U14"), winnerOf("L9"))
	add("U15", LaneUpper, winnerOf("U13"), winnerOf("U14"))
	add("L13", LaneLower, winnerOf("L12"), winnerOf("L11"))
	add("L14", LaneLower, loserOf("U15"), winnerOf("L13"))
	add("f1", LaneFinal, winnerOf("U15"), winnerOf("L14"))
	return contests
}

// tbaPlayoffType returns the matching TBA type, or nil where TBA has none.
func tbaPlayoffType(format Format, numAlliances int) *int {
	playoffType := -1
	switch {
	case format == FormatSingle && numAlliances <= 8:
		playoffType = 0
	case format == FormatDouble && numAlliances == 4:
		playoffType = 11
	case format == FormatDouble && numAlliances >= 5 && numAlliances <= 8:
		playoffType = 10
	}
	if playoffType < 0 {
		return nil
	}
	return &playoffType
}

// Generate builds the bracket for numAlliances by pruning the 16-alliance template.
func Generate(format Format, numAlliances int) (*Bracket, error) {
	if numAlliances < 2 || numAlliances > 16 {
		return nil, fmt.Errorf("alliance count %d outside 2..16", numAlliances)
	}
	if format != FormatSingle && format != FormatDouble {
		return nil, fmt.Errorf("unknown format %q", format)
	}
	idPrefix, name := "single_elim", messages.New("playoff.single_name", "count", numAlliances)
	if format == FormatDouble {
		idPrefix, name = "double_elim", messages.New("playoff.double_name", "count", numAlliances)
	}
	bracket := &Bracket{
		ID:             fmt.Sprintf("%s_%d", idPrefix, numAlliances),
		Name:           name.String(),
		MaxAlliances:   numAlliances,
		TBAPlayoffType: tbaPlayoffType(format, numAlliances),
	}

	// An empty Source means nobody comes from there. A bye's winner is its one real
	// source and it has no loser, so consumers skip straight past it.
	winners, losers := map[string]Source{}, map[string]Source{}
	resolve := func(source Source) Source {
		switch source.Kind {
		case SourceSeed:
			if source.Seed <= numAlliances {
				return source
			}
			return Source{}
		case SourceWinner:
			return winners[source.SetKey]
		}
		return losers[source.SetKey]
	}
	contests := template(format)
	if format == FormatDouble && numAlliances == 2 {
		// The same two alliances would otherwise play a redundant extra round.
		contests = []Contest{{
			SetKey: "f1", Label: "Final", Lane: LaneFinal, WinsRequired: 2, MaxMatchNumber: 3,
			SourceA: seedSource(1), SourceB: seedSource(2),
		}}
	}
	rounds := map[string]int{}
	stageRounds := map[int]int{}
	for _, contest := range contests {
		templateKey := contest.SetKey
		sourceA, sourceB := resolve(contest.SourceA), resolve(contest.SourceB)
		if sourceA.Kind == "" {
			winners[templateKey] = sourceB
			continue
		}
		if sourceB.Kind == "" {
			winners[templateKey] = sourceA
			continue
		}
		contest.SourceA, contest.SourceB = sourceA, sourceB
		if format == FormatDouble && contest.Lane != LaneFinal {
			number := len(bracket.Contests) + 1
			contest.SetKey = fmt.Sprintf("sf%d", number)
			contest.Label = fmt.Sprintf("M%d", number)
		}
		contest.Round = 1 + max(rounds[sourceA.SetKey], rounds[sourceB.SetKey])
		if format == FormatDouble {
			stage := doubleStage(templateKey)
			if stageRounds[stage] == 0 {
				stageRounds[stage] = len(stageRounds) + 1
			}
			contest.Round = stageRounds[stage]
		}
		rounds[contest.SetKey] = contest.Round
		bracket.Contests = append(bracket.Contests, contest)
		winners[templateKey] = winnerOf(contest.SetKey)
		losers[templateKey] = loserOf(contest.SetKey)
	}
	return bracket, nil
}

// Side is the result of one match. Red plays from SourceA and blue from SourceB.
type Side string

const (
	SideRed  Side = "red"
	SideBlue Side = "blue"
	SideTie  Side = "tie"
)

// MatchOutcome is the result of one match in a contest.
type MatchOutcome struct {
	MatchNumber int  `json:"matchNumber"`
	Winner      Side `json:"winner"`
}

// Results holds outcomes by set key.
type Results map[string][]MatchOutcome

// ContestState is a contest's progress. A zero seed means not yet known.
type ContestState struct {
	SetKey         string `json:"setKey"`
	RedSeed        int    `json:"redSeed"`
	BlueSeed       int    `json:"blueSeed"`
	RedWins        int    `json:"redWins"`
	BlueWins       int    `json:"blueWins"`
	Played         int    `json:"played"`
	WinnerSeed     int    `json:"winnerSeed"`
	LoserSeed      int    `json:"loserSeed"`
	Complete       bool   `json:"complete"`
	VisibleMatches []int  `json:"visibleMatches"`
}

// Resolution is the progress of the whole bracket.
type Resolution struct {
	Contests     []ContestState `json:"contests"`
	ChampionSeed int            `json:"championSeed"`
	FinalistSeed int            `json:"finalistSeed"`
	Complete     bool           `json:"complete"`
}

// Resolve works out who plays in each contest and who has advanced.
func (b *Bracket) Resolve(results Results) (*Resolution, error) {
	known := map[string]bool{}
	for _, contest := range b.Contests {
		known[contest.SetKey] = true
	}
	for setKey := range results {
		if !known[setKey] {
			return nil, fmt.Errorf("unknown set key %q", setKey)
		}
	}
	states := map[string]ContestState{}
	resolution := &Resolution{Contests: make([]ContestState, 0, len(b.Contests))}
	seedFrom := func(source Source) int {
		if source.Kind == SourceSeed {
			return source.Seed
		}
		state := states[source.SetKey]
		if source.Kind == SourceWinner {
			return state.WinnerSeed
		}
		return state.LoserSeed
	}
	for _, contest := range b.Contests {
		state := ContestState{
			SetKey: contest.SetKey, RedSeed: seedFrom(contest.SourceA), BlueSeed: seedFrom(contest.SourceB),
			VisibleMatches: []int{},
		}
		outcomes := append([]MatchOutcome(nil), results[contest.SetKey]...)
		sort.Slice(outcomes, func(i, j int) bool { return outcomes[i].MatchNumber < outcomes[j].MatchNumber })
		if len(outcomes) > 0 && (state.RedSeed == 0 || state.BlueSeed == 0) {
			return nil, fmt.Errorf("%s: unresolved sources", contest.SetKey)
		}
		played := map[int]bool{}
		for _, outcome := range outcomes {
			if outcome.MatchNumber < 1 || outcome.MatchNumber > contest.MaxMatchNumber || played[outcome.MatchNumber] {
				return nil, fmt.Errorf("%s: invalid or duplicate match number %d", contest.SetKey, outcome.MatchNumber)
			}
			if state.Complete {
				return nil, fmt.Errorf("%s: outcome after completion", contest.SetKey)
			}
			switch outcome.Winner {
			case SideRed:
				state.RedWins++
			case SideBlue:
				state.BlueWins++
			case SideTie:
			default:
				return nil, fmt.Errorf("%s: invalid winner %q", contest.SetKey, outcome.Winner)
			}
			played[outcome.MatchNumber] = true
			state.Played++
			state.VisibleMatches = append(state.VisibleMatches, outcome.MatchNumber)
			if state.RedWins == contest.WinsRequired {
				state.Complete, state.WinnerSeed, state.LoserSeed = true, state.RedSeed, state.BlueSeed
			}
			if state.BlueWins == contest.WinsRequired {
				state.Complete, state.WinnerSeed, state.LoserSeed = true, state.BlueSeed, state.RedSeed
			}
		}
		if !state.Complete && state.RedSeed != 0 && state.BlueSeed != 0 {
			needed := min(contest.WinsRequired-state.RedWins, contest.WinsRequired-state.BlueWins)
			for number := 1; number <= contest.MaxMatchNumber && needed > 0; number++ {
				if !played[number] {
					state.VisibleMatches = append(state.VisibleMatches, number)
					needed--
				}
			}
		}
		sort.Ints(state.VisibleMatches)
		states[contest.SetKey] = state
		resolution.Contests = append(resolution.Contests, state)
		if contest.Lane == LaneFinal && state.Complete {
			resolution.Complete = true
			resolution.ChampionSeed = state.WinnerSeed
			resolution.FinalistSeed = state.LoserSeed
		}
	}
	return resolution, nil
}

// MatchKeys lists every possible match key in play order.
func (b *Bracket) MatchKeys() []string {
	var keys []string
	for _, contest := range b.Contests {
		for number := 1; number <= contest.MaxMatchNumber; number++ {
			keys = append(keys, fmt.Sprintf("%sm%d", contest.SetKey, number))
		}
	}
	return keys
}

// AdvancementChanged reports whether a change altered who won or lost a contest
// that was already complete.
func AdvancementChanged(before, after *Resolution, setKey string) bool {
	if before == nil {
		return false
	}
	for _, previous := range before.Contests {
		if previous.SetKey != setKey || !previous.Complete {
			continue
		}
		if after != nil {
			for _, current := range after.Contests {
				if current.SetKey == setKey {
					return previous.WinnerSeed != current.WinnerSeed || previous.LoserSeed != current.LoserSeed
				}
			}
		}
		return previous.WinnerSeed != 0 || previous.LoserSeed != 0
	}
	return false
}

// Shared stages keep parallel upper and lower contests in the same scheduling round.
func doubleStage(templateKey string) int {
	switch templateKey {
	case "U1", "U2", "U3", "U4", "U5", "U6", "U7", "U8":
		return 1
	case "L1", "L2", "L3", "L4", "U9", "U10", "U11", "U12":
		return 2
	case "L5", "L6", "L7", "L8":
		return 3
	case "L9", "L10", "U13", "U14":
		return 4
	case "L11", "L12":
		return 5
	case "U15", "L13":
		return 6
	case "L14":
		return 7
	default:
		return 8
	}
}
