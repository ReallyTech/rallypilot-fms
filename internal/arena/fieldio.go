package arena

import (
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

const (
	// matchResetPulse is how long the PLC's match reset output stays on after a
	// match loads, long enough for the PLC to see it at its own poll rate.
	matchResetPulse = 500 * time.Millisecond
	// readyBlinkPeriod is one on-and-off cycle of the green stack light while the
	// field waits to start.
	readyBlinkPeriod = time.Second
)

// setFieldSetup changes the field hardware. Mid-match it waits until the match
// ends, so a running match never loses or gains a stop path.
func (m *machine) setFieldSetup(setup FieldSetup) {
	for i, source := range setup.ButtonSources {
		if source == "" {
			setup.ButtonSources[i] = field.ButtonsNone
		}
	}
	if m.state == StateRunning {
		m.pendingSetup = &setup
		return
	}
	m.setup = setup
	m.pendingSetup = nil
}

// applyFieldInputs takes the PLC and station node readings for the stations whose
// buttons come from them. Stations without physical buttons keep whatever
// setStationStops reported, which is how simulators and tests drive them.
func (m *machine) applyFieldInputs() {
	if m.setup.PLCEnabled {
		// A PLC that stopped answering cannot report the field E-stop. It does not
		// count as pressed; stopPathIntact disables every robot instead.
		m.fieldEStopPressed = m.plc.Healthy && m.plc.FieldEStop
	}
	for i := range m.stations {
		var reading field.StopButtons
		switch m.setup.ButtonSources[i] {
		case field.ButtonsNode:
			reading = m.buttonBoxes[i]
		case field.ButtonsTeamsign:
			reading = m.teamsignBoxes[i]
		case field.ButtonsPLC:
			reading = m.plc.Stations[i]
			reading.Healthy = reading.Healthy && m.plc.Healthy
		default:
			m.stations[i].buttonsHealthy = false
			continue
		}
		m.applyStationButtons(i, reading)
	}
}

func (m *machine) applyStationButtons(index int, reading field.StopButtons) {
	station := &m.stations[index]
	if !reading.Healthy {
		station.buttonsHealthy = false
		// Unknown is not pressed: the robot is disabled by stopPathIntact instead,
		// and nothing is latched for a fault that may only be a network blip.
		station.eStopPressed = false
		station.aStopPressed = false
		if m.state == StateRunning {
			station.buttonsMissed = true
		}
		return
	}

	// A counter that moved means a press, so it latches as if seen: one made while
	// the source was away, or one pressed and released between two reports, which
	// the pressed flag alone would miss. A source that cannot count leaves both at
	// zero.
	if station.knowPresses && m.state == StateRunning {
		if reading.EStopPresses != station.eStopPresses {
			if !station.eStopLatched {
				m.transitioned = true
			}
			station.eStopLatched = true
		}
		if reading.AStopPresses != station.aStopPresses && m.currentKind() == season.PhaseAuto {
			station.aStopLatched = true
			m.transitioned = true
		}
	}
	if !station.buttonsHealthy && m.state == StateRunning {
		// The robot was disabled while the buttons were away; enable it again now.
		m.transitioned = true
	}
	station.buttonsHealthy = true
	station.buttonsMissed = false
	station.eStopPressed = reading.EStopPressed
	station.aStopPressed = reading.AStopPressed
	station.eStopPresses = reading.EStopPresses
	station.aStopPresses = reading.AStopPresses
	station.knowPresses = true
}

// stopPathIntact reports whether every way of stopping this robot works. While one
// is lost the robot is disabled, though nothing latches.
func (m *machine) stopPathIntact(station int) bool {
	if m.setup.PLCEnabled && !m.plc.Healthy {
		return false
	}
	return !m.setup.needsButtons(station) || m.stations[station].buttonsHealthy
}

// setFieldReset tells field staff the field is safe to reset. Like the volunteer
// signal it is for between matches only.
func (m *machine) setFieldReset(on bool) error {
	if m.state == StateRunning {
		return blocked("field.signal_during_match")
	}
	m.fieldReset = on
	if on {
		m.fieldVolunteers = false
	}
	return nil
}

// setFieldVolunteers calls field staff in to count and clear the field.
func (m *machine) setFieldVolunteers(on bool) error {
	if m.state == StateRunning {
		return blocked("field.signal_during_match")
	}
	m.fieldVolunteers = on
	if on {
		m.fieldReset = false
	}
	return nil
}

// allianceReady matches what the stack light means by ready: no E-stop pressed,
// and each robot either bypassed or connected at the right station.
func (m *machine) allianceReady(first int) bool {
	for i := first; i < first+3; i++ {
		station := m.stations[i]
		link := m.links[i]
		if station.eStopPressed {
			return false
		}
		if !station.bypass && (!link.DS || !link.Robot || link.WrongStation != "") {
			return false
		}
	}
	return true
}

// updateFieldReset clears the field reset request once both alliances are ready,
// since field staff must have finished by then.
func (m *machine) updateFieldReset() {
	switch m.state {
	case StatePreStart:
		if m.allianceReady(int(field.R1)) && m.allianceReady(int(field.B1)) {
			m.fieldReset = false
		}
	}
}

// plcOutputs is what the field PLC should show now.
func (m *machine) plcOutputs(now time.Time) field.PLCOutputs {
	outputs := field.PLCOutputs{
		Season:          m.seasonOutputs,
		FieldResetLight: m.fieldReset,
		MatchReset:      now.Before(m.matchResetUntil),
	}
	redReady := m.allianceReady(int(field.R1))
	blueReady := m.allianceReady(int(field.B1))
	switch m.state {
	case StatePreStart:
		outputs.Stack.Red = !redReady
		outputs.Stack.Blue = !blueReady
		bothReady := redReady && blueReady
		blinkOn := now.UnixMilli()%readyBlinkPeriod.Milliseconds() < readyBlinkPeriod.Milliseconds()/2
		outputs.Stack.Green = bothReady && blinkOn
		outputs.Stack.Buzzer = bothReady
	case StateRunning:
		outputs.Stack.Red = !redReady
		outputs.Stack.Blue = !blueReady
		outputs.Stack.Green = true
	case StatePostMatch:
		// Orange means results are not yet final, which is all of post-match.
		outputs.Stack.Orange = true
	}
	return outputs
}
