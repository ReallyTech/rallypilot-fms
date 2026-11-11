package flow

import (
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
)

var scheduleStart = time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)

func scheduledMatch(key string, at time.Time) *event.Match {
	return &event.Match{Key: key, Type: field.MatchQualification, ScheduledTime: at.Unix()}
}

func TestCycleComparesStartsWithTheSchedule(t *testing.T) {
	f := &Flow{}
	f.match = scheduledMatch("qm1", scheduleStart)
	f.noteCycle(scheduleStart.Add(time.Minute))
	if status := f.scheduleStatusLocked(scheduleStart); status.CycleSeconds != 0 {
		t.Fatalf("first match has a cycle: %+v", status)
	}

	// Scheduled seven minutes apart, started seven minutes twelve apart.
	f.match = scheduledMatch("qm2", scheduleStart.Add(7*time.Minute))
	f.noteCycle(scheduleStart.Add(8*time.Minute + 12*time.Second))
	status := f.scheduleStatusLocked(scheduleStart)
	if status.CycleSeconds != 7*60+12 || status.CycleDeltaSeconds != 12 {
		t.Fatalf("cycle: %+v", status)
	}

	// Lunch: a scheduled gap over fifteen minutes is not a cycle.
	f.match = scheduledMatch("qm3", scheduleStart.Add(time.Hour))
	f.noteCycle(scheduleStart.Add(time.Hour))
	if status := f.scheduleStatusLocked(scheduleStart); status.CycleSeconds != 0 {
		t.Fatalf("cycle across lunch: %+v", status)
	}

	// Test matches neither have nor break a cycle.
	f.match = &event.Match{Key: "test", Type: field.MatchTest}
	f.noteCycle(scheduleStart.Add(time.Hour + 3*time.Minute))
	f.match = scheduledMatch("qm4", scheduleStart.Add(time.Hour+7*time.Minute))
	f.noteCycle(scheduleStart.Add(time.Hour + 6*time.Minute))
	if status := f.scheduleStatusLocked(scheduleStart); status.CycleSeconds != 6*60 || status.CycleDeltaSeconds != -60 {
		t.Fatalf("cycle after a test match: %+v", status)
	}
}

func TestLatenessFollowsTheMatchOnTheField(t *testing.T) {
	scheduled := scheduleStart.Add(time.Hour)
	f := &Flow{stage: StagePlaying, match: scheduledMatch("qm10", scheduled)}

	// Before the start: now against the schedule, never early on its own.
	if status := f.scheduleStatusLocked(scheduled.Add(-10 * time.Minute)); !status.LatenessKnown || status.MinutesLate != 0 {
		t.Fatalf("waiting early: %+v", status)
	}
	if status := f.scheduleStatusLocked(scheduled.Add(2 * time.Minute)); status.MinutesLate != 0 {
		t.Fatalf("within the margin: %+v", status)
	}
	if status := f.scheduleStatusLocked(scheduled.Add(5 * time.Minute)); status.MinutesLate != 5 {
		t.Fatalf("waiting late: %+v", status)
	}

	// The previous match started early, and it was close enough to count.
	f.previousMatch = &neighbourMatch{
		scheduled: scheduled.Add(-7 * time.Minute).Unix(),
		startedAt: scheduled.Add(-12 * time.Minute).Unix(),
	}
	if status := f.scheduleStatusLocked(scheduled.Add(-6 * time.Minute)); status.MinutesLate != -5 {
		t.Fatalf("early because the last match was: %+v", status)
	}

	// Running: the start against the schedule.
	f.running, f.startedAt = true, scheduled.Add(-4*time.Minute)
	if status := f.scheduleStatusLocked(scheduled); status.MinutesLate != -4 {
		t.Fatalf("running: %+v", status)
	}

	// Ended: the later of its own start and the next match's slot.
	f.running, f.ended = false, true
	f.nextMatch = &neighbourMatch{scheduled: scheduled.Add(7 * time.Minute).Unix()}
	if status := f.scheduleStatusLocked(scheduled.Add(16 * time.Minute)); status.MinutesLate != 9 {
		t.Fatalf("ended: %+v", status)
	}

	// Tests and unscheduled matches cannot be late.
	f.match = &event.Match{Key: "test", Type: field.MatchTest}
	if status := f.scheduleStatusLocked(scheduled); status.LatenessKnown {
		t.Fatalf("test match: %+v", status)
	}
}
