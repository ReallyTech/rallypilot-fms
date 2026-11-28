package arena

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

// nodeMachine returns a loaded machine whose R1 buttons come from a station node.
func nodeMachine(t *testing.T) *machine {
	t.Helper()
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	setup := FieldSetup{}
	setup.ButtonSources[field.R1] = field.ButtonsNode
	m.setFieldSetup(setup)
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchQualification, Number: 7, Teams: testTeams}))
	return m
}

func reportButtons(m *machine, station field.Station, reading field.StopButtons) {
	m.buttonBoxes[station] = reading
	m.applyFieldInputs()
}

// A station whose buttons the team sign reads takes its readings, and an E-stop
// pressed there stops that robot; the station node's readings are ignored.
func TestTeamsignButtonsStopTheirStation(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	setup := FieldSetup{}
	setup.ButtonSources[field.B2] = field.ButtonsTeamsign
	m.setFieldSetup(setup)
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchQualification, Number: 7, Teams: testTeams}))
	m.applyFieldInputs()
	wantBlocked(t, m.start(testStart), ConditionButtons, "B2")

	m.buttonBoxes[field.B2] = field.StopButtons{Healthy: true}
	m.applyFieldInputs()
	wantBlocked(t, m.start(testStart), ConditionButtons, "B2")

	m.teamsignBoxes[field.B2] = field.StopButtons{Healthy: true}
	m.applyFieldInputs()
	mustOK(t, m.start(testStart))
	m.tick(testStart.Add(time.Second))
	if !m.control(int(field.B2)).Enabled {
		t.Fatal("B2 should run with its team sign buttons healthy")
	}
	m.teamsignBoxes[field.B2] = field.StopButtons{Healthy: true, EStopPressed: true, EStopPresses: 1}
	m.applyFieldInputs()
	m.tick(testStart.Add(2 * time.Second))
	if control := m.control(int(field.B2)); control.Enabled || !control.EStop {
		t.Fatalf("the team sign E-stop must stop B2: %+v", control)
	}
	if !m.control(int(field.B1)).Enabled {
		t.Error("other stations must keep running")
	}
}

func TestDeclaredButtonsMustReportBeforeTheMatch(t *testing.T) {
	m := nodeMachine(t)
	m.applyFieldInputs()
	wantBlocked(t, m.start(testStart), ConditionButtons, "R1")

	// A bypassed robot cannot move, so its buttons need not work.
	mustOK(t, m.setBypass(field.R1, true))
	for _, condition := range m.startConditions() {
		if condition.Code == ConditionButtons {
			t.Errorf("bypassed station still needs buttons: %+v", condition)
		}
	}
	mustOK(t, m.setBypass(field.R1, false))

	reportButtons(m, field.R1, field.StopButtons{Healthy: true})
	reportButtons(m, field.R1, field.StopButtons{})
	wantBlocked(t, m.start(testStart), ConditionButtons, "R1")
}

func TestLostButtonsDisableWithoutLatching(t *testing.T) {
	m := nodeMachine(t)
	reportButtons(m, field.R1, field.StopButtons{Healthy: true, EStopPresses: 3})
	mustOK(t, m.start(testStart))
	m.tick(testStart.Add(time.Second))
	if !m.control(int(field.R1)).Enabled {
		t.Fatal("R1 should be enabled with its buttons healthy")
	}

	reportButtons(m, field.R1, field.StopButtons{})
	if control := m.control(int(field.R1)); control.Enabled || control.EStop {
		t.Fatalf("lost buttons must disable without latching: %+v", control)
	}
	if !m.control(int(field.R2)).Enabled {
		t.Error("other stations must keep running")
	}

	// Back with the same count: nothing was pressed meanwhile, so R1 runs again.
	reportButtons(m, field.R1, field.StopButtons{Healthy: true, EStopPresses: 3})
	if control := m.control(int(field.R1)); !control.Enabled || control.EStop {
		t.Fatalf("recovered buttons should enable R1 again: %+v", control)
	}
}

func TestPressMissedDuringOutageLatches(t *testing.T) {
	m := nodeMachine(t)
	reportButtons(m, field.R1, field.StopButtons{Healthy: true, EStopPresses: 3})
	mustOK(t, m.start(testStart))
	m.tick(testStart.Add(time.Second))

	reportButtons(m, field.R1, field.StopButtons{})
	m.transitioned = false
	// Pressed and released while the node was away: the counter moved.
	reportButtons(m, field.R1, field.StopButtons{Healthy: true, EStopPresses: 4})
	if control := m.control(int(field.R1)); control.Enabled || !control.EStop {
		t.Fatalf("a press missed during the outage must latch: %+v", control)
	}
	if !m.transitioned {
		t.Error("the latch must send packets at once")
	}
}

// A press too short to show as pressed in any report still moves the counter,
// and that alone must stop the robot.
func TestPressBetweenReportsLatches(t *testing.T) {
	m := nodeMachine(t)
	reportButtons(m, field.R1, field.StopButtons{Healthy: true, EStopPresses: 3, AStopPresses: 1})
	// Counts that moved before the match are not presses during it.
	reportButtons(m, field.R1, field.StopButtons{Healthy: true, EStopPresses: 5, AStopPresses: 2})
	mustOK(t, m.start(testStart))
	m.tick(testStart.Add(100 * time.Millisecond))
	if control := m.control(int(field.R1)); !control.Enabled || control.EStop {
		t.Fatalf("presses before the start must not latch: %+v", control)
	}

	// Pressed and released between two reports: never seen pressed, counted once.
	m.transitioned = false
	reportButtons(m, field.R1, field.StopButtons{Healthy: true, EStopPresses: 6, AStopPresses: 2})
	if control := m.control(int(field.R1)); control.Enabled || !control.EStop {
		t.Fatalf("a press between reports must latch: %+v", control)
	}
	if !m.transitioned {
		t.Error("the latch must send packets at once")
	}
	if !m.control(int(field.R2)).Enabled {
		t.Error("other stations must keep running")
	}
}

func TestPLCLossDisablesEveryRobot(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	m.setFieldSetup(FieldSetup{PLCEnabled: true})
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchQualification, Number: 7, Teams: testTeams}))
	m.applyFieldInputs()
	wantBlocked(t, m.start(testStart), ConditionPLC, "")

	m.plc = field.PLCInputs{Healthy: true}
	m.applyFieldInputs()
	mustOK(t, m.start(testStart))
	m.tick(testStart.Add(time.Second))

	m.plc = field.PLCInputs{}
	m.applyFieldInputs()
	for i := range field.NumStations {
		if control := m.control(i); control.Enabled || control.EStop {
			t.Fatalf("station %d with the PLC lost: %+v", i, control)
		}
	}
	if m.state != StateRunning {
		t.Error("the clock keeps running; the FTA decides whether to abort")
	}

	m.plc = field.PLCInputs{Healthy: true, FieldEStop: true}
	m.applyFieldInputs()
	m.tick(testStart.Add(2 * time.Second))
	if m.state != StatePostMatch || !m.aborted {
		t.Errorf("a field E-stop from the PLC must end the match: %s", m.state)
	}
}

func TestBypassDuringMatchDisablesAndRestores(t *testing.T) {
	m := runningMachine(t)
	m.tick(testStart.Add(time.Second))
	m.transitioned = false
	mustOK(t, m.setBypass(field.B2, true))
	if m.control(int(field.B2)).Enabled || !m.transitioned {
		t.Fatal("bypass must disable B2 at once")
	}
	mustOK(t, m.setBypass(field.B2, false))
	if control := m.control(int(field.B2)); !control.Enabled || control.EStop {
		t.Errorf("removing the bypass should enable B2 again: %+v", control)
	}
}

func TestRefereeEStopIsMarked(t *testing.T) {
	m := runningMachine(t)
	mustOK(t, m.softEStop(field.R3))
	if control := m.control(int(field.R3)); !control.EStop || !control.RefereeEStop {
		t.Fatalf("software E-stop: %+v", control)
	}
	m.endMatch(false)
	mustOK(t, m.reset())
	if m.control(int(field.R3)).RefereeEStop {
		t.Error("reset must clear the referee mark")
	}
}

func TestSetupChangeWaitsForTheMatchToEnd(t *testing.T) {
	m := runningMachine(t)
	setup := FieldSetup{PLCEnabled: true}
	m.setFieldSetup(setup)
	if m.setup.PLCEnabled {
		t.Fatal("a running match must keep its setup")
	}
	m.endMatch(false)
	if !m.setup.PLCEnabled {
		t.Error("the new setup should apply once the match ends")
	}
}

func TestStackLight(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchQualification, Number: 7, Teams: testTeams}))
	m.links = allLinked()
	m.links[field.B3] = field.Link{}
	stack := m.plcOutputs(testStart).Stack
	if stack.Red || !stack.Blue || stack.Green || stack.Buzzer {
		t.Errorf("blue not ready: %+v", stack)
	}

	m.links = allLinked()
	on := m.plcOutputs(time.UnixMilli(1000)).Stack
	off := m.plcOutputs(time.UnixMilli(1600)).Stack
	if !on.Green || off.Green || !on.Buzzer {
		t.Errorf("both ready should blink green with the buzzer: %+v / %+v", on, off)
	}

	m.fieldReset = true
	m.updateFieldReset()
	if m.fieldReset {
		t.Error("field reset should clear once both alliances are ready")
	}

	mustOK(t, m.start(testStart))
	if stack := m.plcOutputs(testStart).Stack; !stack.Green || stack.Buzzer {
		t.Errorf("running: %+v", stack)
	}
	m.endMatch(false)
	if stack := m.plcOutputs(testStart).Stack; !stack.Orange || stack.Green {
		t.Errorf("post-match: %+v", stack)
	}
}

func TestSeasonFieldSnapshot(t *testing.T) {
	fieldArena := New(slog.New(slog.DiscardHandler), &recordingDS{}, NoNetwork{}, testTimeline)
	fieldArena.m.plc = field.PLCInputs{Counters: map[string]int{"red_hub_count": 9}}
	fieldArena.m.seasonOutputs = map[string]bool{"red_hub_motor": true}
	fieldArena.publish(testStart)
	snapshot := fieldArena.Snapshot()
	if snapshot.FieldIO.Counters["red_hub_count"] != 9 || !snapshot.FieldIO.Season["red_hub_motor"] {
		t.Fatal(snapshot.FieldIO)
	}
	snapshot.FieldIO.Counters["red_hub_count"] = 20
	if fieldArena.m.plc.Counters["red_hub_count"] != 9 {
		t.Fatal("snapshot aliases PLC inputs")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); fieldArena.Run(ctx) }()
	outputs := map[string]bool{"red_hub_motor": true}
	if err := fieldArena.SetSeasonOutputs(ctx, outputs); err != nil {
		t.Fatal(err)
	}
	outputs["red_hub_motor"] = false
	cancel()
	<-done
	if !fieldArena.m.plcOutputs(testStart).Season["red_hub_motor"] {
		t.Fatal("outputs were not copied")
	}
}

func TestFieldSignalsAreBetweenMatchesAndExclusive(t *testing.T) {
	m := readyMachine(t)
	mustOK(t, m.setFieldVolunteers(true))
	mustOK(t, m.setFieldReset(true))
	if !m.fieldReset || m.fieldVolunteers {
		t.Errorf("reset should replace the volunteer call: reset %v volunteers %v", m.fieldReset, m.fieldVolunteers)
	}
	mustOK(t, m.setFieldVolunteers(true))
	if m.fieldReset || !m.fieldVolunteers {
		t.Errorf("the volunteer call should replace reset: reset %v volunteers %v", m.fieldReset, m.fieldVolunteers)
	}
	mustOK(t, m.start(testStart))
	if m.fieldVolunteers || m.fieldReset {
		t.Error("starting a match must clear both signals")
	}
	var blockedErr *BlockedError
	if err := m.setFieldReset(true); !errors.As(err, &blockedErr) {
		t.Errorf("field reset during a match: %v", err)
	}
	if err := m.setFieldVolunteers(true); !errors.As(err, &blockedErr) {
		t.Errorf("volunteer call during a match: %v", err)
	}
	if got := m.phaseSecondsRemaining(); got != int(testTimeline[0].Duration/time.Second) {
		t.Errorf("phase seconds at the start = %d", got)
	}
}
