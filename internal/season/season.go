// Package season defines what changes from one FRC game to the next.
package season

import "time"

// PhaseKind is how robots behave during a phase.
type PhaseKind string

const (
	PhaseAuto   PhaseKind = "auto"
	PhasePause  PhaseKind = "pause"
	PhaseTeleop PhaseKind = "teleop"
)

// Phase is one segment of the match clock.
type Phase struct {
	Name     string
	Kind     PhaseKind
	Duration time.Duration
}

// Timeline is the ordered phases of a match.
type Timeline []Phase

// Total returns the full length of the match.
func (t Timeline) Total() time.Duration {
	var total time.Duration
	for _, phase := range t {
		total += phase.Duration
	}
	return total
}

// KindDuration returns the combined length of all phases of one kind.
func (t Timeline) KindDuration(kind PhaseKind) time.Duration {
	var total time.Duration
	for _, phase := range t {
		if phase.Kind == kind {
			total += phase.Duration
		}
	}
	return total
}

// FRC2026 is the REBUILT match clock, using the durations Cheesy Arena ships.
func FRC2026() Timeline {
	const shift = 25 * time.Second
	return Timeline{
		{Name: "auto", Kind: PhaseAuto, Duration: 20 * time.Second},
		{Name: "pause", Kind: PhasePause, Duration: 3 * time.Second},
		{Name: "transition_shift", Kind: PhaseTeleop, Duration: 10 * time.Second},
		{Name: "shift_1", Kind: PhaseTeleop, Duration: shift},
		{Name: "shift_2", Kind: PhaseTeleop, Duration: shift},
		{Name: "shift_3", Kind: PhaseTeleop, Duration: shift},
		{Name: "shift_4", Kind: PhaseTeleop, Duration: shift},
		{Name: "endgame", Kind: PhaseTeleop, Duration: 30 * time.Second},
	}
}
