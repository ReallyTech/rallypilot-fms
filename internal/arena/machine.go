package arena

import (
	"errors"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// State is a step in the match lifecycle.
type State string

const (
	StateIdle      State = "idle"       // No match loaded.
	StatePreStart  State = "pre_start"  // Match loaded, waiting on robots.
	StateRunning   State = "running"    // Match clock running.
	StatePostMatch State = "post_match" // Clock stopped, results pending.
)

// NetworkStatus is how far the field network is set up for the loaded teams. It
// never blocks a start: a robot links only through a working network, so the
// station checks already cover it, and an all-bypassed match needs no network.
type NetworkStatus string

const (
	NetworkNone        NetworkStatus = ""            // No match, or a match without Driver Stations.
	NetworkConfiguring NetworkStatus = "configuring" // The access point and router are being programmed.
	NetworkReady       NetworkStatus = "ready"       // Programmed for the loaded teams.
	NetworkFailed      NetworkStatus = "failed"      // Programming failed; networkError says why.
)

// ConditionCode identifies why a match cannot proceed.
type ConditionCode string

const (
	ConditionFieldEStop   ConditionCode = "field_estop"
	ConditionEStop        ConditionCode = "estop"
	ConditionAStop        ConditionCode = "astop"
	ConditionNotConnected ConditionCode = "not_connected"
	ConditionWrongStation ConditionCode = "wrong_station"
	ConditionDSService    ConditionCode = "ds_service"
	ConditionPLC          ConditionCode = "plc"
	ConditionButtons      ConditionCode = "buttons"
)

// Condition is one unmet requirement, naming the station when there is one.
type Condition struct {
	Code    ConditionCode `json:"code"`
	Station string        `json:"station,omitempty"`
	Message string        `json:"message"`
}

// ErrInvalid marks a command with bad input, as opposed to one the current
// match state does not allow.
var ErrInvalid = errors.New("invalid command")

// BlockedError reports a command the current match state does not allow.
type BlockedError struct {
	Text       messages.Text
	Conditions []Condition
}

func (e *BlockedError) Error() string { return e.Text.String() }

// MatchInfo identifies a match and who plays in it.
type MatchInfo struct {
	Type   field.MatchType `json:"type"`
	Number int             `json:"number"`
	// Play counts runs of this match. Zero is treated as the first.
	Play  int                    `json:"play,omitempty"`
	Teams [field.NumStations]int `json:"teams"`
	// Timeline is this match's clock. Empty means the arena's default.
	Timeline season.Timeline `json:"-"`
	// NoDriverStations bypasses every station and leaves the network alone, for
	// robots that run off their own control.
	NoDriverStations bool `json:"-"`
}

type stationState struct {
	bypass       bool
	eStopLatched bool
	aStopLatched bool
	eStopPressed bool
	aStopPressed bool
	// refereeEStop marks a latch set from a control screen rather than a button.
	refereeEStop bool

	// buttonsHealthy says the station's declared button source is reporting.
	buttonsHealthy bool
	// buttonsMissed is set while the source is lost during a match, so that on its
	// return a press made in the meantime can still be found.
	buttonsMissed bool
	eStopPresses  uint32
	aStopPresses  uint32
	knowPresses   bool
}

// FieldSetup is the event's field hardware as the match logic needs it.
type FieldSetup struct {
	// PLCEnabled makes the PLC's field E-stop and health part of every match.
	PLCEnabled    bool
	ButtonSources [field.NumStations]field.ButtonSource
}

// needsButtons reports whether a station's buttons come from a device that must
// be reporting. Stations without physical buttons rely on Driver Station lite mode.
func (s FieldSetup) needsButtons(station int) bool {
	source := s.ButtonSources[station]
	return source == field.ButtonsNode || source == field.ButtonsPLC || source == field.ButtonsTeamsign
}

// machine is the match logic with no goroutines or I/O, so every rule can be
// tested deterministically. Arena serializes all access to it.
type machine struct {
	defaultTimeline season.Timeline
	timeline        season.Timeline

	state    State
	match    MatchInfo
	stations [field.NumStations]stationState

	fieldEStopPressed bool
	aborted           bool
	network           NetworkStatus
	networkError      string

	setup FieldSetup
	// pendingSetup waits for the running match to end before it applies.
	pendingSetup  *FieldSetup
	seasonOutputs map[string]bool
	plc           field.PLCInputs
	buttonBoxes   [field.NumStations]field.StopButtons
	teamsignBoxes [field.NumStations]field.StopButtons
	// fieldReset asks field staff to reset the field; it shows on the field reset light.
	fieldReset bool
	// fieldVolunteers calls field staff in to count and clear the field, Cheesy
	// Arena's "Signal Count". It and fieldReset are never both on.
	fieldVolunteers bool
	matchResetUntil time.Time

	startedAt time.Time
	phase     int
	elapsed   time.Duration

	// Inputs refreshed by Arena before each step.
	links   [field.NumStations]field.Link
	service field.ServiceStatus

	// networkGeneration identifies the latest requested network configuration,
	// so a result from a cancelled attempt is ignored.
	networkGeneration uint64
	// transitioned asks Arena to send DS packets now, not at the next period.
	transitioned bool

	gameData string
	// events holds what Arena has not yet delivered to its subscriber.
	events []Event
}

// EventKind identifies a match milestone.
type EventKind string

const (
	EventStarted EventKind = "started"
	EventPhase   EventKind = "phase"
	EventEnded   EventKind = "ended"
)

// Event reports a match milestone to code outside the control loop.
type Event struct {
	Kind      EventKind
	Phase     string
	PhaseKind season.PhaseKind
	Aborted   bool
	At        time.Time
}

func newMachine(timeline season.Timeline) *machine {
	m := &machine{defaultTimeline: timeline, timeline: timeline, state: StateIdle}
	m.setFieldSetup(FieldSetup{})
	return m
}

func blocked(code string, pairs ...any) error {
	return &BlockedError{Text: messages.New(code, pairs...)}
}

func (m *machine) loadMatch(info MatchInfo) error {
	if m.state != StateIdle && m.state != StatePreStart {
		return blocked("field.cannot_load")
	}
	if !info.Type.Valid() {
		return messages.Wrap(ErrInvalid, "field.unknown_match_type", "type", info.Type)
	}
	if info.Number < 0 {
		return messages.Wrap(ErrInvalid, "field.negative_match_number")
	}
	seen := map[int]bool{}
	for _, team := range info.Teams {
		if team == 0 {
			continue
		}
		if team < 0 || team > field.MaxTeamNumber {
			return messages.Wrap(ErrInvalid, "field.team_out_of_range", "team", team)
		}
		if seen[team] {
			return messages.Wrap(ErrInvalid, "field.team_twice", "team", team)
		}
		seen[team] = true
	}

	timeline := info.Timeline
	if len(timeline) == 0 {
		timeline = m.defaultTimeline
	}
	if len(timeline) == 0 {
		return messages.Wrap(ErrInvalid, "field.no_clock")
	}
	m.timeline = timeline
	m.match = info
	m.state = StatePreStart
	m.aborted = false
	m.networkError = ""
	m.gameData = ""
	for i := range m.stations {
		m.stations[i].bypass = info.Teams[i] == 0 || info.NoDriverStations
		m.stations[i].refereeEStop = false
	}
	m.updateStops()
	// The network follows every load, as Cheesy Arena does, so the crew never
	// has to prepare the field by hand; a changed lineup loads again.
	m.beginNetwork()
	return nil
}

// resetNetwork programs the network again, for a failed attempt or a radio that
// will not link. Latched stops are untouched, as the FMS manual describes.
func (m *machine) resetNetwork() error {
	if m.state != StatePreStart {
		return blocked("field.network_reset_after_start")
	}
	m.beginNetwork()
	return nil
}

func (m *machine) beginNetwork() {
	m.networkGeneration++
	m.networkError = ""
	if m.match.NoDriverStations {
		m.network = NetworkNone
		return
	}
	m.network = NetworkConfiguring
}

// networkDone records how an attempt ended. One that finishes after the match
// starts still counts: it was already programming the access point.
func (m *machine) networkDone(generation uint64, err error) {
	if generation != m.networkGeneration || m.network != NetworkConfiguring {
		return
	}
	if err != nil {
		m.networkError = err.Error()
		m.network = NetworkFailed
		return
	}
	m.network = NetworkReady
}

// setBypass is allowed during a match too: bypassing a robot there disables it
// without the finality of an E-stop, and removing the bypass enables it again.
func (m *machine) setBypass(station field.Station, bypass bool) error {
	switch m.state {
	case StatePreStart, StateRunning:
	default:
		return blocked("field.cannot_change_bypass")
	}
	if !bypass && m.match.Teams[station] == 0 {
		return blocked("field.empty_station_bypass", "station", station)
	}
	if m.stations[station].bypass != bypass && m.state == StateRunning {
		m.transitioned = true
	}
	m.stations[station].bypass = bypass
	return nil
}

// setBypassAll bypasses every station at once.
func (m *machine) setBypassAll() error {
	if m.state != StatePreStart {
		return blocked("field.cannot_change_bypass")
	}
	for i := range m.stations {
		m.stations[i].bypass = true
	}
	return nil
}

func (m *machine) allBypassed() bool {
	for i := range m.stations {
		if !m.stations[i].bypass {
			return false
		}
	}
	return true
}

// startConditions lists everything keeping the match from starting.
func (m *machine) startConditions() []Condition {
	conditions := []Condition{}
	// With every station bypassed, nothing depends on Driver Stations.
	if !m.service.Ready && !m.allBypassed() {
		conditions = append(conditions, Condition{Code: ConditionDSService, Message: messages.New("field.condition.ds_service").String()})
	}
	conditions = append(conditions, m.stopConditions()...)
	var missing []Condition
	// noDS counts the stations in play without a Driver Station, to spot a field-wide outage.
	inPlay, noDS := 0, 0
	for i := range m.stations {
		station := field.Station(i)
		link := m.links[i]
		if m.stations[i].bypass {
			continue
		}
		inPlay++
		if !link.DS {
			noDS++
		}
		if link.WrongStation != "" {
			conditions = append(conditions, Condition{
				Code: ConditionWrongStation, Station: station.String(),
				Message: messages.New("field.condition.wrong_station", "team", m.match.Teams[i], "station", station).String(),
			})
		}
		if !link.DS || !link.Robot {
			missing = append(missing, Condition{
				Code: ConditionNotConnected, Station: station.String(),
				Message: messages.New("field.condition.not_connected", "station", station).String(),
			})
		}
	}
	// Every Driver Station gone at once is one field problem, not one per team.
	if inPlay > 1 && noDS == inPlay {
		return append(conditions, Condition{
			Code: ConditionNotConnected, Message: messages.New("field.condition.no_driver_stations").String(),
		})
	}
	return append(conditions, missing...)
}

func (m *machine) stopConditions() []Condition {
	conditions := []Condition{}
	if m.fieldEStopPressed {
		conditions = append(conditions, Condition{Code: ConditionFieldEStop, Message: messages.New("field.condition.field_estop").String()})
	}
	if m.setup.PLCEnabled && !m.plc.Healthy {
		conditions = append(conditions, Condition{Code: ConditionPLC, Message: messages.New("field.condition.plc").String()})
	}
	for i, station := range m.stations {
		name := field.Station(i).String()
		// A bypassed robot cannot move, so its buttons do not have to work.
		if m.setup.needsButtons(i) && !station.bypass && !station.buttonsHealthy {
			conditions = append(conditions, Condition{
				Code: ConditionButtons, Station: name, Message: messages.New("field.condition.buttons", "station", name).String(),
			})
		}
		if station.eStopPressed {
			conditions = append(conditions, Condition{
				Code: ConditionEStop, Station: name, Message: messages.New("field.condition.estop", "station", name).String(),
			})
		}
		if station.aStopPressed {
			conditions = append(conditions, Condition{
				Code: ConditionAStop, Station: name, Message: messages.New("field.condition.astop", "station", name).String(),
			})
		}
	}
	return conditions
}

func (m *machine) start(now time.Time) error {
	if m.state != StatePreStart {
		return blocked("field.no_match_waiting")
	}
	if conditions := m.startConditions(); len(conditions) > 0 {
		return &BlockedError{Text: messages.New("field.conditions_not_met"), Conditions: conditions}
	}
	m.state = StateRunning
	m.fieldReset = false
	m.fieldVolunteers = false
	m.startedAt = now
	m.phase = 0
	m.elapsed = 0
	m.aborted = false
	m.transitioned = true
	first := m.timeline[0]
	m.events = append(m.events,
		Event{Kind: EventStarted, At: now},
		Event{Kind: EventPhase, Phase: first.Name, PhaseKind: first.Kind, At: now})
	return nil
}

func (m *machine) abort() error {
	if m.state != StateRunning {
		return blocked("field.abort_not_running")
	}
	m.endMatch(true)
	return nil
}

func (m *machine) endMatch(aborted bool) {
	m.state = StatePostMatch
	if m.pendingSetup != nil {
		m.setup = *m.pendingSetup
		m.pendingSetup = nil
	}
	m.aborted = aborted
	m.transitioned = true
	m.events = append(m.events, Event{Kind: EventEnded, Aborted: aborted, At: m.startedAt.Add(m.elapsed)})
}

// softEStop latches a station's E-stop from the control screen. It applies only
// during a match: no robot is enabled outside one, and a latch set then would
// have no release until the next reset.
func (m *machine) softEStop(station field.Station) error {
	if m.state != StateRunning {
		return blocked("field.estop_not_running")
	}
	m.stations[station].eStopLatched = true
	m.stations[station].refereeEStop = true
	m.transitioned = true
	return nil
}

func (m *machine) softFieldEStop() error {
	if m.state != StateRunning {
		return blocked("field.field_estop_not_running")
	}
	for i := range m.stations {
		m.stations[i].eStopLatched = true
		m.stations[i].refereeEStop = true
	}
	m.endMatch(true)
	return nil
}

// reset returns from post-match so the next match can load.
func (m *machine) reset() error {
	if m.state != StatePostMatch {
		return blocked("field.reset_after_match")
	}
	m.state = StatePreStart
	m.aborted = false
	m.gameData = ""
	for i := range m.stations {
		m.stations[i].eStopLatched = false
		m.stations[i].aStopLatched = false
		m.stations[i].refereeEStop = false
	}
	m.updateStops()
	return nil
}

// unload clears the match so nothing can run until another is loaded.
func (m *machine) unload() error {
	if m.state != StateIdle && m.state != StatePreStart {
		return blocked("field.cannot_unload")
	}
	m.state = StateIdle
	m.match = MatchInfo{}
	m.timeline = m.defaultTimeline
	// Forgets any attempt still running; its result would describe no match.
	m.networkGeneration++
	m.network = NetworkNone
	m.networkError = ""
	m.gameData = ""
	for i := range m.stations {
		m.stations[i].bypass = false
	}
	return nil
}

func (m *machine) setGameData(data string) {
	m.gameData = data
	m.transitioned = true
}

func (m *machine) setStationStops(station field.Station, eStop, aStop bool) {
	m.stations[station].eStopPressed = eStop
	m.stations[station].aStopPressed = aStop
	m.updateStops()
}

func (m *machine) setFieldEStop(pressed bool) {
	m.fieldEStopPressed = pressed
	m.updateStops()
}

// updateStops applies the latching rules. An E-stop holds until the match is
// reset. An A-stop holds until autonomous ends.
func (m *machine) updateStops() {
	inMatch := m.state == StateRunning || m.state == StatePostMatch
	for i := range m.stations {
		station := &m.stations[i]
		if station.eStopPressed || m.fieldEStopPressed {
			if !station.eStopLatched && m.state == StateRunning {
				m.transitioned = true
			}
			station.eStopLatched = true
		} else if !inMatch {
			station.eStopLatched = false
		}
		if station.aStopPressed {
			if !station.aStopLatched && m.state == StateRunning {
				m.transitioned = true
			}
			station.aStopLatched = true
		} else if m.currentKind() != season.PhaseAuto {
			station.aStopLatched = false
		}
	}
	if m.fieldEStopPressed && m.state == StateRunning {
		m.endMatch(true)
	}
}

// currentKind returns the running phase's kind, or "" outside a match.
func (m *machine) currentKind() season.PhaseKind {
	if m.state != StateRunning {
		return ""
	}
	return m.timeline[m.phase].Kind
}

// tick advances the match clock.
func (m *machine) tick(now time.Time) {
	if m.state == StateRunning {
		m.elapsed = now.Sub(m.startedAt)
		if m.elapsed >= m.timeline.Total() {
			m.endMatch(false)
		} else {
			kindBefore := m.currentKind()
			phaseBefore := m.phase
			boundary := time.Duration(0)
			for i, phase := range m.timeline {
				boundary += phase.Duration
				if m.elapsed < boundary {
					m.phase = i
					break
				}
			}
			if m.currentKind() != kindBefore {
				m.transitioned = true
			}
			if m.phase != phaseBefore {
				phase := m.timeline[m.phase]
				m.events = append(m.events, Event{Kind: EventPhase, Phase: phase.Name, PhaseKind: phase.Kind, At: now})
			}
		}
	}
	m.updateStops()
}

func (m *machine) control(i int) field.Control {
	station := m.stations[i]
	control := field.Control{
		Team:  m.match.Teams[i],
		EStop: station.eStopLatched,
		AStop: station.aStopLatched || station.aStopPressed,

		RefereeEStop: station.refereeEStop,
	}
	switch m.state {
	case StateRunning:
		kind := m.currentKind()
		control.Auto = kind == season.PhaseAuto
		control.Enabled = kind != season.PhasePause && !station.bypass && !station.eStopLatched &&
			control.Team != 0 && !(control.Auto && control.AStop) && m.stopPathIntact(i)
	case StatePostMatch:
	default:
		control.Auto = true // Robots wait in autonomous mode before a match.
	}
	return control
}

// secondsRemaining is the countdown sent to Driver Stations. During the pause
// it shows the coming teleop length, and before a match the coming auto length.
// phaseSecondsRemaining is how long the current phase of a running match has
// left, so scorers can see the next hub change coming.
func (m *machine) phaseSecondsRemaining() int {
	if m.state != StateRunning {
		return 0
	}
	var end time.Duration
	for i := 0; i <= m.phase && i < len(m.timeline); i++ {
		end += m.timeline[i].Duration
	}
	return max(int((end-m.elapsed+time.Second-1)/time.Second), 0)
}

func (m *machine) secondsRemaining() int {
	auto := m.timeline.KindDuration(season.PhaseAuto)
	teleop := m.timeline.KindDuration(season.PhaseTeleop)
	var remaining time.Duration
	switch m.state {
	case StateIdle, StatePostMatch:
	case StateRunning:
		switch m.currentKind() {
		case season.PhaseAuto:
			remaining = auto - m.elapsed
		case season.PhasePause:
			remaining = teleop
		default:
			remaining = m.timeline.Total() - m.elapsed
		}
	default:
		remaining = auto
	}
	return max(int((remaining+time.Second-1)/time.Second), 0)
}

func (m *machine) frame() field.Frame {
	frame := field.Frame{
		MatchType:        m.match.Type,
		MatchNumber:      m.match.Number,
		SecondsRemaining: m.secondsRemaining(),
		ReplayNumber:     m.match.Play,
		GameData:         m.gameData,
	}
	for i := range frame.Stations {
		frame.Stations[i] = m.control(i)
	}
	return frame
}
