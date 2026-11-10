// Package diag keeps cheap timing statistics for the diagnostics endpoint: how
// regularly the control loop and the Driver Station sender run, and how long a
// control loop step takes. Recording never allocates and never blocks for long,
// so it is safe inside the control loop.
package diag

import (
	"slices"
	"sync"
	"time"
)

// windowSize is how many recent samples the percentiles cover.
const windowSize = 2048

// Summary describes recent samples, in milliseconds.
type Summary struct {
	Samples int     `json:"samples"`
	P50Ms   float64 `json:"p50Ms"`
	P99Ms   float64 `json:"p99Ms"`
	MaxMs   float64 `json:"maxMs"`
	// OverBudget counts samples, over the whole run, above the budget given to New.
	OverBudget int64 `json:"overBudget"`
	// WorstMs is the largest sample over the whole run.
	WorstMs float64 `json:"worstMs"`
}

// Durations collects durations in a fixed-size window.
type Durations struct {
	mu         sync.Mutex
	budget     time.Duration
	window     [windowSize]time.Duration
	next       int
	filled     int
	overBudget int64
	worst      time.Duration
}

// New returns a collector that counts samples above budget; zero disables the count.
func New(budget time.Duration) *Durations {
	return &Durations{budget: budget}
}

// Add records one sample.
func (d *Durations) Add(sample time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.window[d.next] = sample
	d.next = (d.next + 1) % windowSize
	d.filled = min(d.filled+1, windowSize)
	if d.budget > 0 && sample > d.budget {
		d.overBudget++
	}
	d.worst = max(d.worst, sample)
}

// Summary describes the samples so far. It sorts a copy, so it costs more than
// Add, but it only runs when someone asks.
func (d *Durations) Summary() Summary {
	d.mu.Lock()
	samples := slices.Clone(d.window[:d.filled])
	overBudget, worst := d.overBudget, d.worst
	d.mu.Unlock()
	summary := Summary{Samples: len(samples), OverBudget: overBudget, WorstMs: milliseconds(worst)}
	if len(samples) == 0 {
		return summary
	}
	slices.Sort(samples)
	summary.P50Ms = milliseconds(samples[len(samples)/2])
	summary.P99Ms = milliseconds(samples[min(len(samples)-1, len(samples)*99/100)])
	summary.MaxMs = milliseconds(samples[len(samples)-1])
	return summary
}

func milliseconds(duration time.Duration) float64 {
	return float64(duration.Microseconds()) / 1000
}

// Intervals measures the time between successive events, such as loop ticks.
type Intervals struct {
	durations *Durations
	mu        sync.Mutex
	last      time.Time
}

// NewIntervals returns an interval collector that counts gaps above budget.
func NewIntervals(budget time.Duration) *Intervals {
	return &Intervals{durations: New(budget)}
}

// Mark records the gap since the previous Mark.
func (i *Intervals) Mark(now time.Time) {
	i.mu.Lock()
	previous := i.last
	i.last = now
	i.mu.Unlock()
	if !previous.IsZero() {
		i.durations.Add(now.Sub(previous))
	}
}

// Summary describes the recent gaps.
func (i *Intervals) Summary() Summary {
	return i.durations.Summary()
}
