// Package allianceselect runs the live alliance selection. The rules are in plain
// functions over State, so each is testable without a database, and the whole state
// is stored after every step, so a crash during the ceremony loses nothing.
package allianceselect

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	minAlliances = 2
	maxAlliances = 16

	firstRoundPickTime = 45 * time.Second
	laterRoundPickTime = 90 * time.Second
)

// ErrInvalid marks a step the rules do not allow right now.
var ErrInvalid = errors.New("invalid alliance selection step")

// Alliance is one alliance as selection fills it. The first pick is the captain.
type Alliance struct {
	Seed  int   `json:"seed"`
	Picks []int `json:"picks"`
}

// Available is a team not on an alliance.
type Available struct {
	Team     int  `json:"team"`
	Rank     int  `json:"rank"`
	Declined bool `json:"declined"`
}

// progress is everything Undo restores.
type progress struct {
	Alliances []Alliance `json:"alliances"`
	Round     int        `json:"round"`
	// Queue holds the seeds still to pick this round; the first is on the clock.
	Queue []int `json:"queue"`
	// Ranked lists eligible teams in rank order. A withdrawn team leaves it.
	Ranked   []int `json:"ranked"`
	Declined []int `json:"declined"`
}

func (p progress) clone() progress {
	alliances := make([]Alliance, len(p.Alliances))
	for i, alliance := range p.Alliances {
		alliances[i] = Alliance{Seed: alliance.Seed, Picks: slices.Clone(alliance.Picks)}
	}
	return progress{
		Alliances: alliances, Round: p.Round, Queue: slices.Clone(p.Queue),
		Ranked: slices.Clone(p.Ranked), Declined: slices.Clone(p.Declined),
	}
}

// State is a selection in progress.
type State struct {
	progress
	TeamsPerAlliance int `json:"teamsPerAlliance"`
	// RankOf keeps each team's original standing, for display.
	RankOf        map[int]int `json:"rankOf"`
	TimerEndsAtMs int64       `json:"timerEndsAtMs"`
	History       []progress  `json:"history"`
}

// Start seats the top teams as captains. Ranked is every team in rank order.
func Start(ranked []int, numAlliances, teamsPerAlliance int) (*State, error) {
	if numAlliances < minAlliances || numAlliances > maxAlliances {
		return nil, fmt.Errorf("%w: 聯盟數必須是 %d 到 %d", ErrInvalid, minAlliances, maxAlliances)
	}
	if teamsPerAlliance < 1 {
		return nil, fmt.Errorf("%w: 每聯盟至少要有一隊", ErrInvalid)
	}
	if len(ranked) < numAlliances*teamsPerAlliance {
		return nil, fmt.Errorf("%w: 只有 %d 隊，不夠組成 %d 個 %d 隊的聯盟",
			ErrInvalid, len(ranked), numAlliances, teamsPerAlliance)
	}
	state := &State{
		progress:         progress{Ranked: slices.Clone(ranked), Declined: []int{}, Round: 1},
		TeamsPerAlliance: teamsPerAlliance,
		RankOf:           make(map[int]int, len(ranked)),
		History:          []progress{},
	}
	for i, team := range ranked {
		state.RankOf[team] = i + 1
	}
	for i := range numAlliances {
		state.Alliances = append(state.Alliances, Alliance{Seed: i + 1, Picks: []int{ranked[i]}})
	}
	state.fillQueue()
	return state, nil
}

// fillQueue sets the order for the current round: rounds alternate direction, or
// marks the selection complete when every slot is filled.
func (s *State) fillQueue() {
	s.Queue = []int{}
	if s.Round >= s.TeamsPerAlliance {
		return
	}
	for _, alliance := range s.Alliances {
		s.Queue = append(s.Queue, alliance.Seed)
	}
	if s.Round%2 == 0 {
		slices.Reverse(s.Queue)
	}
}

// Complete reports whether every alliance is full.
func (s *State) Complete() bool {
	return len(s.Queue) == 0
}

// CurrentSeed returns the alliance on the clock, or 0 when complete.
func (s *State) CurrentSeed() int {
	if s.Complete() {
		return 0
	}
	return s.Queue[0]
}

// PickTime is how long the alliance on the clock has this round.
func (s *State) PickTime() time.Duration {
	if s.Round == 1 {
		return firstRoundPickTime
	}
	return laterRoundPickTime
}

func (s *State) allianceWith(team int) *Alliance {
	for i := range s.Alliances {
		if slices.Contains(s.Alliances[i].Picks, team) {
			return &s.Alliances[i]
		}
	}
	return nil
}

// AvailableTeams lists teams not on an alliance, in rank order.
func (s *State) AvailableTeams() []Available {
	available := []Available{}
	for _, team := range s.Ranked {
		if s.allianceWith(team) == nil {
			available = append(available, Available{
				Team: team, Rank: s.RankOf[team], Declined: slices.Contains(s.Declined, team),
			})
		}
	}
	return available
}

// checkInvitable refuses a team the alliance on the clock cannot invite: anyone
// declined, on a full alliance, or ranked above its captain.
func (s *State) checkInvitable(team int) error {
	if s.Complete() {
		return fmt.Errorf("%w: 聯盟選擇已完成", ErrInvalid)
	}
	if !slices.Contains(s.Ranked, team) {
		return fmt.Errorf("%w: 隊伍 %d 不能被選", ErrInvalid, team)
	}
	if slices.Contains(s.Declined, team) {
		return fmt.Errorf("%w: 隊伍 %d 已拒絕過，不能再被邀請", ErrInvalid, team)
	}
	current := &s.Alliances[s.CurrentSeed()-1]
	if slices.Contains(current.Picks, team) {
		return fmt.Errorf("%w: 隊伍 %d 已在這個聯盟", ErrInvalid, team)
	}
	if owner := s.allianceWith(team); owner != nil && len(owner.Picks) > 1 {
		return fmt.Errorf("%w: 隊伍 %d 已在聯盟 %d", ErrInvalid, team, owner.Seed)
	}
	if slices.Index(s.Ranked, team) < slices.Index(s.Ranked, current.Picks[0]) {
		return fmt.Errorf("%w: 只能邀請排名低於隊長的隊伍", ErrInvalid)
	}
	return nil
}

// remember keeps the current progress so Undo can return to it. Only rule steps
// are remembered, not the timer.
func (s *State) remember() {
	s.History = append(s.History, s.progress.clone())
}

// Accept puts a team on the alliance on the clock. If it was a captain below, every
// captain under it moves up and the next highest ranked team becomes the last captain.
func (s *State) Accept(team int) error {
	if err := s.checkInvitable(team); err != nil {
		return err
	}
	s.remember()
	if owner := s.allianceWith(team); owner != nil {
		s.promoteFrom(owner.Seed, team)
	}
	s.place(team)
	return nil
}

// promoteFrom empties a captain's seat and moves later captains up. The leaving team is
// named because, when it is being picked, it is on no alliance for a moment and must
// not be seated again.
func (s *State) promoteFrom(seed, leavingTeam int) {
	last := len(s.Alliances) - 1
	for i := seed - 1; i < last; i++ {
		s.Alliances[i].Picks[0] = s.Alliances[i+1].Picks[0]
	}
	s.Alliances[last].Picks = []int{}
	for _, team := range s.Ranked {
		if team != leavingTeam && s.allianceWith(team) == nil {
			s.Alliances[last].Picks = []int{team}
			return
		}
	}
}

// place fills the current slot and moves on.
func (s *State) place(team int) {
	current := &s.Alliances[s.CurrentSeed()-1]
	current.Picks = append(current.Picks, team)
	s.Queue = s.Queue[1:]
	s.TimerEndsAtMs = 0
	if len(s.Queue) == 0 {
		s.Round++
		s.fillQueue()
	}
}

// openSlots counts the picks still to be made.
func (s *State) openSlots() int {
	open := 0
	for _, alliance := range s.Alliances {
		open += s.TeamsPerAlliance - len(alliance.Picks)
	}
	return open
}

func (s *State) invitableCount() int {
	count := 0
	for _, available := range s.AvailableTeams() {
		if !available.Declined {
			count++
		}
	}
	return count
}

// Decline strikes a team: it cannot be invited again, though it can still become a
// captain if its rank is reached. A decline that would leave too few teams to fill the
// alliances is refused, because the selection could then never finish.
func (s *State) Decline(team int) error {
	if err := s.checkInvitable(team); err != nil {
		return err
	}
	if s.allianceWith(team) == nil && s.invitableCount()-1 < s.openSlots() {
		return fmt.Errorf("%w: 再拒絕就沒有足夠隊伍填滿聯盟", ErrInvalid)
	}
	s.remember()
	s.Declined = append(s.Declined, team)
	s.TimerEndsAtMs = 0
	return nil
}

// Skip applies when the pick timer runs out. The alliance goes to the back of the round,
// which must finish before the next begins. If it is already the last, it gets the next
// highest ranked team, as game manual T605 says.
func (s *State) Skip() error {
	if s.Complete() {
		return fmt.Errorf("%w: 聯盟選擇已完成", ErrInvalid)
	}
	s.remember()
	if len(s.Queue) > 1 {
		s.Queue = append(s.Queue[1:], s.Queue[0])
		s.TimerEndsAtMs = 0
		return nil
	}
	for _, available := range s.AvailableTeams() {
		if !available.Declined {
			s.place(available.Team)
			return nil
		}
	}
	s.History = s.History[:len(s.History)-1]
	return fmt.Errorf("%w: 沒有隊伍可以補上", ErrInvalid)
}

// Withdraw removes a team that is absent, per game manual T601: captains below it move up.
func (s *State) Withdraw(team int) error {
	if !slices.Contains(s.Ranked, team) {
		return fmt.Errorf("%w: 隊伍 %d 不在名單上", ErrInvalid, team)
	}
	owner := s.allianceWith(team)
	if owner != nil && len(owner.Picks) > 1 {
		return fmt.Errorf("%w: 隊伍 %d 已在聯盟中，請先復原", ErrInvalid, team)
	}
	if !slices.Contains(s.Declined, team) && s.invitableCount()-1 < s.openSlots() {
		return fmt.Errorf("%w: 移除後沒有足夠隊伍填滿聯盟", ErrInvalid)
	}
	s.remember()
	s.Ranked = slices.DeleteFunc(s.Ranked, func(candidate int) bool { return candidate == team })
	if owner != nil {
		s.promoteFrom(owner.Seed, team)
	}
	return nil
}

// Undo reverses the last step.
func (s *State) Undo() error {
	if len(s.History) == 0 {
		return fmt.Errorf("%w: 沒有可以復原的步驟", ErrInvalid)
	}
	s.progress = s.History[len(s.History)-1]
	s.History = s.History[:len(s.History)-1]
	s.TimerEndsAtMs = 0
	return nil
}

// StartTimer puts the alliance on the clock for this round's pick time.
func (s *State) StartTimer(now time.Time) error {
	if s.Complete() {
		return fmt.Errorf("%w: 聯盟選擇已完成", ErrInvalid)
	}
	s.TimerEndsAtMs = now.Add(s.PickTime()).UnixMilli()
	return nil
}

// StopTimer takes the alliance off the clock.
func (s *State) StopTimer() {
	s.TimerEndsAtMs = 0
}
