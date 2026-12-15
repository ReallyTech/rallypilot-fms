package arena

import (
	"errors"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
)

var (
	testStart    = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	testTeams    = [field.NumStations]int{254, 1678, 1114, 971, 118, 2056}
	testTimeline = season.Timeline{
		{Name: "auto", Kind: season.PhaseAuto, Duration: 15 * time.Second},
		{Name: "pause", Kind: season.PhasePause, Duration: 3 * time.Second},
		{Name: "teleop", Kind: season.PhaseTeleop, Duration: 100 * time.Second},
	}
)

func allLinked() [field.NumStations]field.Link {
	var links [field.NumStations]field.Link
	for i := range links {
		links[i] = field.Link{DS: true, Radio: true, Rio: true, Robot: true}
	}
	return links
}

// readyMachine returns a loaded machine with the network set up and all robots connected.
func readyMachine(t *testing.T) *machine {
	t.Helper()
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchQualification, Number: 7, Teams: testTeams}))
	m.networkDone(m.networkGeneration, nil)
	if m.state != StatePreStart || m.network != NetworkReady {
		t.Fatalf("state = %s, network = %s", m.state, m.network)
	}
	return m
}

func runningMachine(t *testing.T) *machine {
	t.Helper()
	m := readyMachine(t)
	mustOK(t, m.start(testStart))
	return m
}

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func wantBlocked(t *testing.T, err error, code ConditionCode, station string) {
	t.Helper()
	var blockedErr *BlockedError
	if !errors.As(err, &blockedErr) {
		t.Fatalf("err = %v, want BlockedError", err)
	}
	for _, condition := range blockedErr.Conditions {
		if condition.Code == code && condition.Station == station {
			return
		}
	}
	t.Fatalf("conditions %+v lack %s at %q", blockedErr.Conditions, code, station)
}

func TestNothingEnabledOutsideAMatch(t *testing.T) {
	m := newMachine(testTimeline)
	check := func(label string) {
		t.Helper()
		for i := range field.NumStations {
			if m.control(i).Enabled {
				t.Errorf("%s: station %d enabled", label, i)
			}
		}
	}
	check("idle")
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams}))
	check("pre_start, network configuring")
	m.networkDone(m.networkGeneration, nil)
	check("pre_start, network ready")
	mustOK(t, m.start(testStart))
	mustOK(t, m.abort())
	check("post_match")
}

func TestMatchPhases(t *testing.T) {
	m := runningMachine(t)
	cases := []struct {
		at        time.Duration
		state     State
		enabled   bool
		auto      bool
		remaining int
	}{
		{0, StateRunning, true, true, 15},
		{14500 * time.Millisecond, StateRunning, true, true, 1},
		{15 * time.Second, StateRunning, false, false, 100},
		{18 * time.Second, StateRunning, true, false, 100},
		{117 * time.Second, StateRunning, true, false, 1},
		{118 * time.Second, StatePostMatch, false, false, 0},
	}
	for _, c := range cases {
		m.tick(testStart.Add(c.at))
		control := m.control(int(field.R1))
		if m.state != c.state || control.Enabled != c.enabled || control.Auto != c.auto {
			t.Errorf("at %v: state=%s enabled=%v auto=%v", c.at, m.state, control.Enabled, control.Auto)
		}
		if got := m.secondsRemaining(); got != c.remaining {
			t.Errorf("at %v: remaining = %d, want %d", c.at, got, c.remaining)
		}
	}
	if m.aborted {
		t.Error("a match that ran to the end must not be marked aborted")
	}
}

func TestEnableTransitionsRequestImmediatePackets(t *testing.T) {
	m := runningMachine(t)
	if !m.transitioned {
		t.Error("start did not request immediate packets")
	}
	m.transitioned = false

	m.tick(testStart.Add(5 * time.Second))
	if m.transitioned {
		t.Error("mid-phase tick requested immediate packets")
	}
	m.tick(testStart.Add(15 * time.Second))
	if !m.transitioned {
		t.Error("auto to pause did not request immediate packets")
	}
	m.transitioned = false
	m.tick(testStart.Add(18 * time.Second))
	if !m.transitioned {
		t.Error("pause to teleop did not request immediate packets")
	}
}

func TestPhaseChangeWithinOneKindKeepsPacketCadence(t *testing.T) {
	m := newMachine(frc2026.Game{}.DefaultTimeline())
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams}))
	mustOK(t, m.start(testStart))
	m.tick(testStart.Add(30 * time.Second))
	m.transitioned = false

	m.tick(testStart.Add(33 * time.Second)) // transition_shift to shift_1
	if m.timeline[m.phase].Name != "shift_1" {
		t.Fatalf("phase = %s", m.timeline[m.phase].Name)
	}
	if m.transitioned {
		t.Error("teleop shift change should not force packets")
	}
}

func TestStartRequiresConnectedOrBypassed(t *testing.T) {
	m := readyMachine(t)
	m.links[field.B2] = field.Link{DS: true, Radio: true}

	err := m.start(testStart)
	wantBlocked(t, err, ConditionNotConnected, "B2")
	if m.state != StatePreStart {
		t.Fatalf("blocked start changed state to %s", m.state)
	}

	mustOK(t, m.setBypass(field.B2, true))
	mustOK(t, m.start(testStart))
	if m.control(int(field.B2)).Enabled {
		t.Error("bypassed station must stay disabled")
	}
	if !m.control(int(field.B1)).Enabled {
		t.Error("other stations should be enabled")
	}
}

func TestStartRequiresALoadedMatchAndService(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	if _, ok := m.start(testStart).(*BlockedError); !ok {
		t.Fatal("start with no match loaded")
	}

	m = readyMachine(t)
	m.service = field.ServiceStatus{}
	wantBlocked(t, m.start(testStart), ConditionDSService, "")
}

// Robots link only through a working network, so the network itself never
// blocks a start: linked robots start while it is still configuring or failed.
func TestNetworkNeverBlocksStart(t *testing.T) {
	for name, finish := range map[string]func(*machine){
		"configuring": func(*machine) {},
		"failed":      func(m *machine) { m.networkDone(m.networkGeneration, errors.New("router unreachable")) },
	} {
		m := newMachine(testTimeline)
		m.service = field.ServiceStatus{Ready: true}
		m.links = allLinked()
		mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams}))
		finish(m)
		if err := m.start(testStart); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStartBlockedByWrongStation(t *testing.T) {
	m := readyMachine(t)
	m.links[field.R3].WrongStation = "B1"
	wantBlocked(t, m.start(testStart), ConditionWrongStation, "R3")
}

func TestPressedStopsBlockStartAndNameStation(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams}))

	m.setStationStops(field.R2, true, false)
	wantBlocked(t, m.start(testStart), ConditionEStop, "R2")
	m.setStationStops(field.R2, false, true)
	wantBlocked(t, m.start(testStart), ConditionAStop, "R2")
	m.setStationStops(field.R2, false, false)
	m.setFieldEStop(true)
	wantBlocked(t, m.start(testStart), ConditionFieldEStop, "")
	m.setFieldEStop(false)
	mustOK(t, m.start(testStart))
}

func TestStationEStopLatchesUntilReset(t *testing.T) {
	m := runningMachine(t)
	m.setStationStops(field.R1, true, false)
	if !m.transitioned {
		t.Error("E-stop did not request immediate packets")
	}
	m.setStationStops(field.R1, false, false) // Button released mid-match.
	m.tick(testStart.Add(20 * time.Second))

	if control := m.control(int(field.R1)); control.Enabled || !control.EStop {
		t.Errorf("released E-stop must stay latched: %+v", control)
	}
	if !m.control(int(field.R2)).Enabled {
		t.Error("other stations must keep running")
	}
	m.tick(testStart.Add(200 * time.Second))
	if !m.control(int(field.R1)).EStop {
		t.Error("E-stop must hold through post-match")
	}
	mustOK(t, m.reset())
	if m.control(int(field.R1)).EStop {
		t.Error("reset must clear a released E-stop")
	}
}

func TestResetKeepsEStopWhileButtonHeld(t *testing.T) {
	m := runningMachine(t)
	m.setStationStops(field.R1, true, false)
	mustOK(t, m.abort())
	mustOK(t, m.reset())
	if !m.control(int(field.R1)).EStop {
		t.Error("held button must keep E-stop active")
	}
	wantBlocked(t, m.start(testStart), ConditionEStop, "R1")
}

func TestAStopDisablesOnlyAutonomous(t *testing.T) {
	m := runningMachine(t)
	m.setStationStops(field.B1, false, true)
	if m.control(int(field.B1)).Enabled {
		t.Error("A-stop must disable the robot in auto")
	}
	m.setStationStops(field.B1, false, false)
	m.tick(testStart.Add(time.Second))
	if m.control(int(field.B1)).Enabled {
		t.Error("released A-stop must hold through auto")
	}
	m.tick(testStart.Add(18 * time.Second))
	control := m.control(int(field.B1))
	if !control.Enabled || control.AStop {
		t.Errorf("A-stop must clear when teleop starts: %+v", control)
	}
}

func TestFieldEStopEndsMatchAndLatchesAll(t *testing.T) {
	m := runningMachine(t)
	m.setFieldEStop(true)
	if m.state != StatePostMatch || !m.aborted {
		t.Fatalf("state=%s aborted=%v", m.state, m.aborted)
	}
	for i := range field.NumStations {
		if control := m.control(i); control.Enabled || !control.EStop {
			t.Errorf("station %d: %+v", i, control)
		}
	}
}

func TestSoftwareStops(t *testing.T) {
	m := readyMachine(t)
	if _, ok := m.softEStop(field.R1).(*BlockedError); !ok {
		t.Error("software E-stop outside a match should be refused")
	}
	mustOK(t, m.start(testStart))
	mustOK(t, m.softEStop(field.R1))
	if control := m.control(int(field.R1)); control.Enabled || !control.EStop {
		t.Errorf("after soft E-stop: %+v", control)
	}
	mustOK(t, m.softFieldEStop())
	if m.state != StatePostMatch || !m.aborted || !m.control(int(field.B3)).EStop {
		t.Errorf("after soft field E-stop: state=%s aborted=%v", m.state, m.aborted)
	}
}

func TestAbortStopsRobotsWithoutEStop(t *testing.T) {
	m := runningMachine(t)
	mustOK(t, m.abort())
	control := m.control(int(field.R1))
	if m.state != StatePostMatch || !m.aborted || control.Enabled || control.EStop {
		t.Errorf("state=%s aborted=%v control=%+v", m.state, m.aborted, control)
	}
	if !m.transitioned {
		t.Error("abort did not request immediate packets")
	}
}

func TestLoadConfiguresNetworkAndIgnoresStaleResults(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams}))
	if m.network != NetworkConfiguring {
		t.Fatalf("load: network = %s", m.network)
	}
	stale := m.networkGeneration

	// A changed lineup loads again and asks for a new attempt.
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: [field.NumStations]int{254}}))
	m.networkDone(stale, nil)
	if m.network != NetworkConfiguring {
		t.Fatalf("stale result finished the new attempt: %s", m.network)
	}
	m.networkDone(m.networkGeneration, nil)
	if m.network != NetworkReady {
		t.Fatalf("network = %s", m.network)
	}

	stale = m.networkGeneration
	mustOK(t, m.unload())
	m.networkDone(stale, nil)
	if m.network != NetworkNone {
		t.Fatalf("result after unload: network = %s", m.network)
	}
}

func TestNetworkFailureCanBeRetried(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams}))
	m.networkDone(m.networkGeneration, errors.New("router unreachable"))
	if m.state != StatePreStart || m.network != NetworkFailed || m.networkError != "router unreachable" {
		t.Fatalf("state=%s network=%s error=%q", m.state, m.network, m.networkError)
	}
	mustOK(t, m.resetNetwork())
	if m.network != NetworkConfiguring || m.networkError != "" {
		t.Errorf("retry: network=%s error=%q", m.network, m.networkError)
	}
}

func TestResetNetworkKeepsLatchedStops(t *testing.T) {
	m := readyMachine(t)
	m.stations[field.R1].eStopLatched = true
	m.stations[field.R1].eStopPressed = true
	mustOK(t, m.resetNetwork())
	if m.network != NetworkConfiguring || !m.stations[field.R1].eStopLatched {
		t.Fatalf("network=%s latched=%v", m.network, m.stations[field.R1].eStopLatched)
	}
}

func TestLoadMatchValidation(t *testing.T) {
	m := newMachine(testTimeline)
	invalid := []MatchInfo{
		{Type: "scrimmage"},
		{Type: field.MatchTest, Number: -1},
		{Type: field.MatchTest, Teams: [field.NumStations]int{254, 254}},
		{Type: field.MatchTest, Teams: [field.NumStations]int{-1}},
		{Type: field.MatchTest, Teams: [field.NumStations]int{field.MaxTeamNumber + 1}},
	}
	for _, info := range invalid {
		if err := m.loadMatch(info); !errors.Is(err, ErrInvalid) {
			t.Errorf("loadMatch(%+v) = %v", info, err)
		}
	}
	if m.state != StateIdle {
		t.Errorf("invalid load changed state to %s", m.state)
	}
}

func TestEmptyStationIsBypassedAndCannotBeUnbypassed(t *testing.T) {
	m := newMachine(testTimeline)
	m.service = field.ServiceStatus{Ready: true}
	m.links = allLinked()
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: [field.NumStations]int{254}}))
	if !m.stations[field.R2].bypass {
		t.Error("empty station must be bypassed")
	}
	if m.setBypass(field.R2, false) == nil {
		t.Error("empty station must not leave bypass")
	}
	mustOK(t, m.start(testStart))
	if m.control(int(field.R2)).Enabled {
		t.Error("empty station must not be enabled")
	}
}

func TestCommandsRefusedInWrongState(t *testing.T) {
	m := runningMachine(t)
	for name, err := range map[string]error{
		"load":        m.loadMatch(MatchInfo{Type: field.MatchTest}),
		"resetNet":    m.resetNetwork(),
		"reset":       m.reset(),
		"doubleStart": m.start(testStart.Add(time.Second)),
	} {
		if _, ok := err.(*BlockedError); !ok {
			t.Errorf("%s while running: %v", name, err)
		}
	}
	if m.state != StateRunning || !m.startedAt.Equal(testStart) {
		t.Errorf("refused commands changed the match: %s %v", m.state, m.startedAt)
	}
}

func TestNoDriverStations(t *testing.T) {
	m := newMachine(testTimeline)
	// The DS service never came up and nothing is connected.
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams, NoDriverStations: true}))
	for i, station := range m.stations {
		if !station.bypass {
			t.Errorf("station %d not bypassed", i)
		}
	}
	if m.network != NetworkNone {
		t.Errorf("a match without Driver Stations asked for the network: %s", m.network)
	}
	if conditions := m.startConditions(); len(conditions) != 0 {
		t.Errorf("conditions = %+v", conditions)
	}
	mustOK(t, m.start(time.Unix(100, 0)))

	// Stops still count without Driver Stations.
	other := newMachine(testTimeline)
	mustOK(t, other.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams, NoDriverStations: true}))
	other.setFieldEStop(true)
	if err := other.start(time.Unix(100, 0)); err == nil {
		t.Error("start with the field stop pressed")
	}
}

func TestBypassAll(t *testing.T) {
	m := newMachine(testTimeline)
	if err := m.setBypassAll(); err == nil {
		t.Error("bypass with no match loaded")
	}
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams}))
	m.networkDone(m.networkGeneration, nil)
	blockedByService := false
	for _, condition := range m.startConditions() {
		blockedByService = blockedByService || condition.Code == ConditionDSService
	}
	if !blockedByService {
		t.Error("a service that is down should block a match using it")
	}
	mustOK(t, m.setBypassAll())
	if conditions := m.startConditions(); len(conditions) != 0 {
		t.Errorf("conditions with everyone bypassed = %+v", conditions)
	}
}

func TestMatchBringsItsOwnClock(t *testing.T) {
	m := newMachine(testTimeline)
	custom := season.Timeline{{Name: "teleop", Kind: season.PhaseTeleop, Duration: 40 * time.Second}}
	mustOK(t, m.loadMatch(MatchInfo{Type: field.MatchTest, Teams: testTeams, Timeline: custom}))
	if got := m.timeline.Total(); got != 40*time.Second {
		t.Errorf("clock = %v", got)
	}
	mustOK(t, m.unload())
	if got := m.timeline.Total(); got != testTimeline.Total() {
		t.Errorf("clock after unload = %v", got)
	}
	empty := newMachine(nil)
	if err := empty.loadMatch(MatchInfo{Type: field.MatchTest}); !errors.Is(err, ErrInvalid) {
		t.Errorf("no clock: %v", err)
	}
}

func TestFRC2026Timeline(t *testing.T) {
	timeline := frc2026.Game{}.DefaultTimeline()
	if got := timeline.KindDuration(season.PhaseAuto); got != 20*time.Second {
		t.Errorf("auto = %v", got)
	}
	if got := timeline.KindDuration(season.PhaseTeleop); got != 140*time.Second {
		t.Errorf("teleop = %v", got)
	}
	if got := timeline.Total(); got != 163*time.Second {
		t.Errorf("total = %v", got)
	}
}

// TestFieldWideOutageIsOneCondition checks that every Driver Station missing at
// once reads as one field problem rather than one per station.
func TestFieldWideOutageIsOneCondition(t *testing.T) {
	m := readyMachine(t)
	for i := range m.links {
		m.links[i] = field.Link{}
	}
	conditions := m.startConditions()
	if len(conditions) != 1 || conditions[0].Code != ConditionNotConnected || conditions[0].Station != "" {
		t.Fatalf("conditions = %+v", conditions)
	}
	m.links[field.R1] = field.Link{DS: true}
	if conditions := m.startConditions(); len(conditions) != field.NumStations {
		t.Fatalf("with one Driver Station back, want one condition per station: %+v", conditions)
	}
}
