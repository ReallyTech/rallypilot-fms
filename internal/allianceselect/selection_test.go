package allianceselect

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func rankedTeams(count int) []int {
	teams := make([]int, count)
	for i := range teams {
		teams[i] = 100 + i
	}
	return teams
}

func mustStart(t *testing.T, ranked []int, numAlliances, teamsPerAlliance int) *State {
	t.Helper()
	state, err := Start(ranked, numAlliances, teamsPerAlliance)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantInvalid(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v, want invalid", err)
	}
}

func picks(state *State, seed int) []int {
	return state.Alliances[seed-1].Picks
}

func TestStartNeedsEnoughTeams(t *testing.T) {
	for _, c := range []struct{ teams, alliances, perAlliance int }{{8, 1, 2}, {40, 17, 2}, {8, 4, 3}, {8, 4, 0}} {
		_, err := Start(rankedTeams(c.teams), c.alliances, c.perAlliance)
		wantInvalid(t, err)
	}
}

func TestRoundsAlternateDirection(t *testing.T) {
	state := mustStart(t, rankedTeams(12), 4, 3)
	if !reflect.DeepEqual(picks(state, 3), []int{102}) || state.CurrentSeed() != 1 {
		t.Fatalf("start = %+v", state.progress)
	}
	order := []int{}
	nextTeam := 104
	for !state.Complete() {
		order = append(order, state.CurrentSeed())
		mustOK(t, state.Accept(nextTeam))
		nextTeam++
	}
	if want := []int{1, 2, 3, 4, 4, 3, 2, 1}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v", order)
	}
	if want := []int{100, 104, 111}; !reflect.DeepEqual(picks(state, 1), want) {
		t.Errorf("alliance 1 = %v", picks(state, 1))
	}
	if state.CurrentSeed() != 0 {
		t.Errorf("current = %d", state.CurrentSeed())
	}
	wantInvalid(t, state.Accept(112))
	wantInvalid(t, state.Skip())
	wantInvalid(t, state.StartTimer(time.Now()))
}

func TestSmallerAlliancesHaveFewerRounds(t *testing.T) {
	state := mustStart(t, rankedTeams(4), 2, 2)
	mustOK(t, state.Accept(102))
	mustOK(t, state.Accept(103))
	if !state.Complete() {
		t.Errorf("should finish after one round: %+v", state.progress)
	}
	if single := mustStart(t, rankedTeams(4), 3, 1); !single.Complete() {
		t.Error("alliances of one need no picks")
	}
}

func TestPickingACaptainPromotesThoseBelow(t *testing.T) {
	state := mustStart(t, rankedTeams(12), 4, 3)
	mustOK(t, state.Accept(101)) // Alliance 1 picks the second captain.
	if !reflect.DeepEqual(picks(state, 1), []int{100, 101}) {
		t.Errorf("alliance 1 = %v", picks(state, 1))
	}
	captains := []int{picks(state, 2)[0], picks(state, 3)[0], picks(state, 4)[0]}
	if want := []int{102, 103, 104}; !reflect.DeepEqual(captains, want) {
		t.Errorf("captains = %v", captains)
	}
	if state.CurrentSeed() != 2 {
		t.Errorf("current = %d", state.CurrentSeed())
	}
	// Nobody on an alliance with a partner can be taken, nor anyone ranked above the captain.
	wantInvalid(t, state.Accept(100))
	wantInvalid(t, state.Accept(102))
	wantInvalid(t, state.Accept(999))
}

func TestDeclinedTeamCannotBeInvitedButCanBeCaptain(t *testing.T) {
	state := mustStart(t, rankedTeams(14), 4, 3)
	mustOK(t, state.Decline(104))
	wantInvalid(t, state.Accept(104))
	if state.CurrentSeed() != 1 {
		t.Errorf("a decline must keep the same alliance on the clock: %d", state.CurrentSeed())
	}
	if available := state.AvailableTeams(); available[0].Team != 104 || !available[0].Declined {
		t.Errorf("available = %+v", available[0])
	}
	// A captain below is taken, so the declined team is next in line for a captain's seat.
	mustOK(t, state.Accept(101))
	if picks(state, 4)[0] != 104 {
		t.Errorf("last captain = %v", picks(state, 4))
	}
}

func TestDeclineCannotStrandTheSelection(t *testing.T) {
	state := mustStart(t, rankedTeams(4), 2, 2)
	wantInvalid(t, state.Decline(102))
}

func TestSkipGoesToTheBackAndLastGetsNextTeam(t *testing.T) {
	state := mustStart(t, rankedTeams(6), 2, 3)
	mustOK(t, state.Skip())
	if state.CurrentSeed() != 2 {
		t.Fatalf("current = %d", state.CurrentSeed())
	}
	mustOK(t, state.Accept(102))
	if state.CurrentSeed() != 1 {
		t.Fatalf("skipped alliance should return: %d", state.CurrentSeed())
	}
	mustOK(t, state.Skip()) // The last of the round is given the next highest team.
	if !reflect.DeepEqual(picks(state, 1), []int{100, 103}) {
		t.Errorf("alliance 1 = %v", picks(state, 1))
	}
	if state.Round != 2 {
		t.Errorf("round = %d", state.Round)
	}
}

func TestWithdrawMovesCaptainsUp(t *testing.T) {
	state := mustStart(t, rankedTeams(8), 2, 3)
	mustOK(t, state.Withdraw(100))
	if picks(state, 1)[0] != 101 || picks(state, 2)[0] != 102 {
		t.Errorf("captains = %v %v", picks(state, 1), picks(state, 2))
	}
	mustOK(t, state.Withdraw(107))
	wantInvalid(t, state.Withdraw(107))
	if len(state.AvailableTeams()) != 4 {
		t.Errorf("available = %+v", state.AvailableTeams())
	}
	mustOK(t, state.Accept(103))
	wantInvalid(t, state.Withdraw(103))
	full := mustStart(t, rankedTeams(4), 2, 2)
	wantInvalid(t, full.Withdraw(103))
}

func TestUndoRestoresEveryStep(t *testing.T) {
	state := mustStart(t, rankedTeams(16), 4, 3)
	wantInvalid(t, state.Undo())
	before := state.progress.clone()
	steps := []func() error{
		func() error { return state.Accept(101) },
		func() error { return state.Decline(105) },
		state.Skip,
		func() error { return state.Withdraw(110) },
	}
	for _, step := range steps {
		mustOK(t, step())
	}
	for range steps {
		mustOK(t, state.Undo())
	}
	if !reflect.DeepEqual(state.progress, before) {
		t.Errorf("after undo = %+v, want %+v", state.progress, before)
	}
}

func TestTimerLengthFollowsTheRound(t *testing.T) {
	state := mustStart(t, rankedTeams(6), 2, 3)
	now := time.Unix(1000, 0)
	mustOK(t, state.StartTimer(now))
	if state.TimerEndsAtMs != now.Add(45*time.Second).UnixMilli() {
		t.Errorf("first round ends = %d", state.TimerEndsAtMs)
	}
	mustOK(t, state.Accept(102))
	if state.TimerEndsAtMs != 0 {
		t.Error("a pick should stop the timer")
	}
	mustOK(t, state.Accept(103))
	mustOK(t, state.StartTimer(now))
	if state.TimerEndsAtMs != now.Add(90*time.Second).UnixMilli() {
		t.Errorf("second round ends = %d", state.TimerEndsAtMs)
	}
	state.StopTimer()
	if state.TimerEndsAtMs != 0 {
		t.Error("timer did not stop")
	}
}

func TestLastStepNamesWhatUndoWouldReverse(t *testing.T) {
	state := mustStart(t, rankedTeams(16), 4, 3)
	if state.Last != nil {
		t.Fatalf("last at start = %+v", state.Last)
	}
	mustOK(t, state.Accept(110))
	if want := (Step{Action: ActionAccept, Seed: 1, Team: 110}); state.Last == nil || *state.Last != want {
		t.Errorf("after accept: last = %+v, want %+v", state.Last, want)
	}
	mustOK(t, state.Decline(111))
	if want := (Step{Action: ActionDecline, Seed: 2, Team: 111}); state.Last == nil || *state.Last != want {
		t.Errorf("after decline: last = %+v, want %+v", state.Last, want)
	}
	mustOK(t, state.Undo())
	if want := (Step{Action: ActionAccept, Seed: 1, Team: 110}); state.Last == nil || *state.Last != want {
		t.Errorf("after undo: last = %+v, want %+v", state.Last, want)
	}
}
