package diag

import (
	"testing"
	"time"
)

func TestDurationsSummary(t *testing.T) {
	durations := New(15 * time.Millisecond)
	if summary := durations.Summary(); summary.Samples != 0 || summary.MaxMs != 0 {
		t.Fatalf("empty summary: %+v", summary)
	}
	for sample := 1; sample <= 100; sample++ {
		durations.Add(time.Duration(sample) * time.Millisecond)
	}
	summary := durations.Summary()
	if summary.Samples != 100 || summary.P50Ms != 51 || summary.P99Ms != 100 || summary.MaxMs != 100 {
		t.Errorf("summary: %+v", summary)
	}
	if summary.OverBudget != 85 || summary.WorstMs != 100 {
		t.Errorf("budget and worst: %+v", summary)
	}
}

func TestDurationsWindowKeepsWorst(t *testing.T) {
	durations := New(0)
	durations.Add(time.Second)
	for range windowSize {
		durations.Add(time.Millisecond)
	}
	summary := durations.Summary()
	if summary.Samples != windowSize || summary.MaxMs != 1 {
		t.Errorf("the old sample should have left the window: %+v", summary)
	}
	if summary.WorstMs != 1000 || summary.OverBudget != 0 {
		t.Errorf("worst is over the whole run, and a zero budget counts nothing: %+v", summary)
	}
}

func TestIntervals(t *testing.T) {
	intervals := NewIntervals(15 * time.Millisecond)
	start := time.Unix(1_800_000_000, 0)
	for tick := range 5 {
		intervals.Mark(start.Add(time.Duration(tick*10) * time.Millisecond))
	}
	intervals.Mark(start.Add(70 * time.Millisecond))
	summary := intervals.Summary()
	if summary.Samples != 5 || summary.MaxMs != 30 || summary.OverBudget != 1 {
		t.Errorf("intervals: %+v", summary)
	}
}
