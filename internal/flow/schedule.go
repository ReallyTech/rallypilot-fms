package flow

import (
	"context"
	"math"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
)

// These follow Cheesy Arena's event status.
const (
	// maxExpectedCycle is the longest scheduled gap still counted as one cycle;
	// longer gaps, such as lunch, are not.
	maxExpectedCycle = 15 * time.Minute
	// maxNeighbourGap is the longest scheduled gap over which the previous match's
	// lateness still carries to the next.
	maxNeighbourGap = 20 * time.Minute
	// onScheduleMinutes is how far off the schedule still counts as on time.
	onScheduleMinutes = 2.5
)

// ScheduleStatus tells the scoring table how the event keeps to its schedule.
type ScheduleStatus struct {
	// CycleSeconds is the time between the last two match starts, or zero when
	// it is unknown or the scheduled gap was too long to count.
	CycleSeconds int `json:"cycleSeconds,omitempty"`
	// CycleDeltaSeconds is how much slower (positive) or faster (negative) than
	// scheduled that cycle ran.
	CycleDeltaSeconds int `json:"cycleDeltaSeconds,omitempty"`
	// LatenessKnown is false for test matches, replays and unscheduled matches.
	LatenessKnown bool `json:"latenessKnown"`
	// MinutesLate is how far behind (positive) or ahead (negative) the event
	// runs, in whole minutes; zero within the on-time margin.
	MinutesLate int `json:"minutesLate,omitempty"`
}

// neighbourMatch is a scheduled match next to the loaded one.
type neighbourMatch struct {
	scheduled int64 // Unix seconds
	startedAt int64 // Unix seconds, zero if not played
}

// findNeighbours looks up the matches scheduled just before and after match.
func (f *Flow) findNeighbours(ctx context.Context, match event.Match) (previous, next *neighbourMatch, err error) {
	if match.Type == field.MatchTest || match.ScheduledTime == 0 {
		return nil, nil, nil
	}
	level, err := event.ListMatches(ctx, f.cfg.DB, match.Type)
	if err != nil {
		return nil, nil, err
	}
	var shown []event.Match
	for _, candidate := range level {
		if !candidate.Hidden && candidate.ScheduledTime > 0 {
			shown = append(shown, candidate)
		}
	}
	for i, candidate := range shown {
		if candidate.Key != match.Key {
			continue
		}
		if i > 0 {
			before := shown[i-1]
			startedAt, err := f.cfg.Results.LastStartedAt(ctx, before.Key)
			if err != nil {
				return nil, nil, err
			}
			previous = &neighbourMatch{scheduled: before.ScheduledTime, startedAt: startedAt}
		}
		if i+1 < len(shown) {
			next = &neighbourMatch{scheduled: shown[i+1].ScheduledTime}
		}
		break
	}
	return previous, next, nil
}

// noteCycle records a match start and works out the cycle since the last one.
// The caller holds f.mu.
func (f *Flow) noteCycle(startedAt time.Time) {
	if f.match == nil || f.match.Type == field.MatchTest || f.match.ScheduledTime == 0 {
		return
	}
	f.cycle, f.cycleDelta = 0, 0
	expected := time.Duration(f.match.ScheduledTime-f.lastScheduled) * time.Second
	if !f.lastStart.IsZero() && f.lastScheduled > 0 && expected > 0 && expected <= maxExpectedCycle {
		f.cycle = startedAt.Sub(f.lastStart).Truncate(time.Second)
		f.cycleDelta = f.cycle - expected
	}
	f.lastStart = startedAt
	f.lastScheduled = f.match.ScheduledTime
}

// scheduleStatusLocked builds the status as of now. The caller holds f.mu.
func (f *Flow) scheduleStatusLocked(now time.Time) ScheduleStatus {
	status := ScheduleStatus{
		CycleSeconds:      int(f.cycle / time.Second),
		CycleDeltaSeconds: int(f.cycleDelta / time.Second),
	}
	minutesLate, known := f.minutesLateLocked(now)
	if !known {
		return status
	}
	status.LatenessKnown = true
	if math.Abs(minutesLate) > onScheduleMinutes {
		status.MinutesLate = int(minutesLate)
	}
	return status
}

func (f *Flow) minutesLateLocked(now time.Time) (float64, bool) {
	match := f.match
	if match == nil || match.Type == field.MatchTest || match.ScheduledTime == 0 {
		return 0, false
	}
	scheduled := time.Unix(match.ScheduledTime, 0)
	switch {
	case f.running:
		return f.startedAt.Sub(scheduled).Minutes(), true
	case f.ended:
		late := f.startedAt.Sub(scheduled).Minutes()
		if f.nextMatch != nil {
			late = math.Max(late, now.Sub(time.Unix(f.nextMatch.scheduled, 0)).Minutes())
		}
		return late, true
	case f.stage == StagePlaying && !match.Complete():
		late := now.Sub(scheduled).Minutes()
		previous := f.previousMatch
		if previous != nil && previous.startedAt > 0 &&
			time.Duration(match.ScheduledTime-previous.scheduled)*time.Second <= maxNeighbourGap {
			return math.Max(late, float64(previous.startedAt-previous.scheduled)/60), true
		}
		return math.Max(late, 0), true
	}
	return 0, false
}
