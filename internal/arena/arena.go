// Package arena runs the match. One goroutine owns all match state and applies
// commands in order; hardware and network work happens elsewhere, so a stalled
// device can never delay the match clock.
package arena

import (
	"context"
	"log/slog"
	"maps"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/diag"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

const (
	tickPeriod = 10 * time.Millisecond
	// Milestones are few, so this only fills if the subscriber has stalled.
	eventBuffer = 64
)

// DriverStations is the DS service as the arena sees it. These calls must
// return promptly: they run on the control loop.
type DriverStations interface {
	Update(frame field.Frame, immediate bool)
	Links() [field.NumStations]field.Link
	Status() field.ServiceStatus
}

// Network prepares the field network for a match. It runs off the control loop
// and must honour ctx.
type Network interface {
	Configure(ctx context.Context, teams [field.NumStations]int) error
}

// FieldIO is the field PLC as the arena sees it. Both calls must return at once:
// they run on the control loop.
type FieldIO interface {
	Inputs() field.PLCInputs
	SetOutputs(field.PLCOutputs)
}

// ButtonBoxes reports the station nodes' stop buttons. It must return at once.
type ButtonBoxes interface {
	Buttons() [field.NumStations]field.StopButtons
}

// NoNetwork is for fields where nothing needs reprogramming between matches.
type NoNetwork struct{}

// Configure succeeds immediately.
func (NoNetwork) Configure(context.Context, [field.NumStations]int) error { return nil }

// StationSnapshot is the public state of one station.
type StationSnapshot struct {
	Station string     `json:"station"`
	Team    int        `json:"team"`
	Bypass  bool       `json:"bypass"`
	Enabled bool       `json:"enabled"`
	EStop   bool       `json:"eStop"`
	AStop   bool       `json:"aStop"`
	Link    field.Link `json:"link"`
	// RefereeEStop marks an E-stop pressed by field staff rather than the team.
	RefereeEStop bool           `json:"refereeEStop"`
	Buttons      ButtonSnapshot `json:"buttons"`
}

// ButtonSnapshot is how a station's physical stop buttons are doing.
type ButtonSnapshot struct {
	Source field.ButtonSource `json:"source"`
	// Healthy is false while a declared source is not reporting.
	Healthy bool `json:"healthy"`
}

// FieldIOSnapshot is the field PLC and what it shows.
type FieldIOSnapshot struct {
	Counters   map[string]int  `json:"counters,omitempty"`
	Season     map[string]bool `json:"season,omitempty"`
	PLCEnabled bool            `json:"plcEnabled"`
	PLCHealthy bool            `json:"plcHealthy"`
	FieldReset bool            `json:"fieldReset"`
	// FieldVolunteers calls field staff in to count and clear the field.
	FieldVolunteers bool             `json:"fieldVolunteers"`
	Stack           field.StackLight `json:"stack"`
}

// Snapshot is the public state of the field. It is broadcast without login, so
// it must never hold secrets.
type Snapshot struct {
	// Revision increases when anything other than the clock changes.
	Revision uint64 `json:"revision"`
	// ServerTimeMs lets clients estimate clock offset for their countdowns.
	ServerTimeMs     int64           `json:"serverTimeMs"`
	State            State           `json:"state"`
	Phase            string          `json:"phase,omitempty"`
	MatchType        field.MatchType `json:"matchType,omitempty"`
	MatchNumber      int             `json:"matchNumber"`
	MatchTimeMs      int64           `json:"matchTimeMs"`
	SecondsRemaining int             `json:"secondsRemaining"`
	// PhaseSecondsRemaining counts down the current phase of a running match.
	PhaseSecondsRemaining int                 `json:"phaseSecondsRemaining"`
	Aborted               bool                `json:"aborted"`
	GameData              string              `json:"gameData,omitempty"`
	Network               NetworkStatus       `json:"network,omitempty"`
	NetworkError          string              `json:"networkError,omitempty"`
	FieldEStop            bool                `json:"fieldEStop"`
	CanStart              bool                `json:"canStart"`
	StartConditions       []Condition         `json:"startConditions"`
	Service               field.ServiceStatus `json:"dsService"`
	// NoDriverStations marks a match run on the clock alone.
	NoDriverStations bool              `json:"noDriverStations,omitempty"`
	FieldIO          FieldIOSnapshot   `json:"fieldIO"`
	Stations         []StationSnapshot `json:"stations"`
}

type command struct {
	apply func(now time.Time) error
	reply chan error
}

// Arena serializes commands onto the match state machine.
type Arena struct {
	log     *slog.Logger
	ds      DriverStations
	network Network
	// plc and buttonBoxes are optional; nil means none attached.
	plc         FieldIO
	buttonBoxes ButtonBoxes
	// teamsigns reports the stop buttons on the team signs; nil means none.
	teamsigns ButtonBoxes
	m         *machine
	commands  chan command
	stopped   chan struct{}
	events    chan Event
	snapshot  atomic.Pointer[Snapshot]
	// tickIntervals and stepDurations show whether the loop keeps its period.
	tickIntervals *diag.Intervals
	stepDurations *diag.Durations

	lastComparable *Snapshot
	revision       uint64
	startedNetwork uint64
	cancelNetwork  context.CancelFunc
	lastNetworkErr string
	// networkFailedAt is when the last attempt to program the field network failed, for the retry.
	networkFailedAt time.Time
}

// New returns an Arena. Call Run to start it.
func New(log *slog.Logger, ds DriverStations, network Network, timeline season.Timeline) *Arena {
	a := &Arena{
		log:      log,
		ds:       ds,
		network:  network,
		m:        newMachine(timeline),
		commands: make(chan command),
		stopped:  make(chan struct{}),
		events:   make(chan Event, eventBuffer),
		// A tick more than half a period late, or a step longer than half a period,
		// is worth counting.
		tickIntervals: diag.NewIntervals(tickPeriod * 3 / 2),
		stepDurations: diag.New(tickPeriod / 2),
	}
	a.publish(time.Now())
	return a
}

// AttachField connects the field PLC and station nodes. Call it before Run.
func (a *Arena) AttachField(plc FieldIO, buttonBoxes ButtonBoxes) {
	a.plc = plc
	a.buttonBoxes = buttonBoxes
}

// AttachTeamsigns connects the team signs, for stations whose buttons they read.
// Call it before Run.
func (a *Arena) AttachTeamsigns(signs ButtonBoxes) {
	a.teamsigns = signs
}

// Run owns the match until ctx ends, then leaves every robot disabled.
func (a *Arena) Run(ctx context.Context) {
	defer close(a.stopped)
	ticker := time.NewTicker(tickPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if a.cancelNetwork != nil {
				a.cancelNetwork()
			}
			var frame field.Frame
			for i := range frame.Stations {
				frame.Stations[i].Team = a.m.match.Teams[i]
			}
			a.ds.Update(frame, true)
			return
		case cmd := <-a.commands:
			now := time.Now()
			a.refreshInputs()
			cmd.reply <- cmd.apply(now)
			a.step(now)
		case now := <-ticker.C:
			a.tickIntervals.Mark(now)
			stepStarted := time.Now()
			a.refreshInputs()
			a.step(now)
			a.stepDurations.Add(time.Since(stepStarted))
		}
	}
}

func (a *Arena) refreshInputs() {
	a.m.links = a.ds.Links()
	a.m.service = a.ds.Status()
	if a.plc != nil {
		a.m.plc = a.plc.Inputs()
	}
	if a.buttonBoxes != nil {
		a.m.buttonBoxes = a.buttonBoxes.Buttons()
	}
	if a.teamsigns != nil {
		a.m.teamsignBoxes = a.teamsigns.Buttons()
	}
	a.m.applyFieldInputs()
}

func (a *Arena) step(now time.Time) {
	a.m.tick(now)
	a.m.updateFieldReset()
	if a.plc != nil {
		a.plc.SetOutputs(a.m.plcOutputs(now))
	}
	a.retryNetwork(now)
	a.syncNetwork()
	a.ds.Update(a.m.frame(), a.m.transitioned)
	a.m.transitioned = false
	a.deliverEvents()
	a.publish(now)
	if a.m.networkError != a.lastNetworkErr {
		a.lastNetworkErr = a.m.networkError
		if a.m.networkError != "" {
			a.log.Error("network configuration failed", "error", a.m.networkError)
		}
	}
}

// deliverEvents hands milestones to the subscriber without ever blocking the loop.
func (a *Arena) deliverEvents() {
	for _, event := range a.m.events {
		select {
		case a.events <- event:
		default:
			a.log.Error("match event dropped", "kind", event.Kind, "phase", event.Phase)
		}
	}
	a.m.events = a.m.events[:0]
}

// Events delivers match milestones in order.
func (a *Arena) Events() <-chan Event {
	return a.events
}

// networkRetryDelay is how long a failed field network waits before it is programmed again.
const networkRetryDelay = 10 * time.Second

// retryNetwork programs the field network again a while after it failed, so a
// fixed access point recovers without anyone pressing reset.
func (a *Arena) retryNetwork(now time.Time) {
	if a.m.network != NetworkFailed {
		a.networkFailedAt = time.Time{}
		return
	}
	if a.networkFailedAt.IsZero() {
		a.networkFailedAt = now
		return
	}
	if a.m.state == StatePreStart && now.Sub(a.networkFailedAt) >= networkRetryDelay {
		a.networkFailedAt = time.Time{}
		a.m.beginNetwork()
	}
}

// syncNetwork starts the attempt the machine asked for and cancels stale ones.
func (a *Arena) syncNetwork() {
	generation := a.m.networkGeneration
	if generation == a.startedNetwork {
		return
	}
	a.startedNetwork = generation
	if a.cancelNetwork != nil {
		a.cancelNetwork()
		a.cancelNetwork = nil
	}
	if a.m.network != NetworkConfiguring {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.cancelNetwork = cancel
	teams := a.m.match.Teams
	go func() {
		defer cancel()
		err := a.network.Configure(ctx, teams)
		_ = a.do(context.Background(), func(time.Time) error {
			a.m.networkDone(generation, err)
			return nil
		})
	}()
}

func (a *Arena) publish(now time.Time) {
	m := a.m
	conditions := m.startConditions()
	// Reuse immutable published maps until a point changes, avoiding per-tick map allocations.
	var counters map[string]int
	var outputs map[string]bool
	if a.lastComparable != nil {
		counters = a.lastComparable.FieldIO.Counters
		outputs = a.lastComparable.FieldIO.Season
	}
	if !maps.Equal(counters, m.plc.Counters) {
		counters = maps.Clone(m.plc.Counters)
	}
	if !maps.Equal(outputs, m.seasonOutputs) {
		outputs = maps.Clone(m.seasonOutputs)
	}
	snapshot := &Snapshot{
		State:            m.state,
		MatchType:        m.match.Type,
		MatchNumber:      m.match.Number,
		Aborted:          m.aborted,
		GameData:         m.gameData,
		Network:          m.network,
		NetworkError:     m.networkError,
		FieldEStop:       m.fieldEStopPressed,
		CanStart:         m.state == StatePreStart && len(conditions) == 0,
		StartConditions:  conditions,
		Service:          m.service,
		NoDriverStations: m.match.NoDriverStations,
		FieldIO: FieldIOSnapshot{
			Counters:        counters,
			Season:          outputs,
			PLCEnabled:      m.setup.PLCEnabled,
			PLCHealthy:      m.plc.Healthy,
			FieldReset:      m.fieldReset,
			FieldVolunteers: m.fieldVolunteers,
			// The blink is left out so the snapshot changes only on real events.
			Stack: m.plcOutputs(time.Time{}).Stack,
		},
		Stations: make([]StationSnapshot, field.NumStations),
	}
	for i := range snapshot.Stations {
		control := m.control(i)
		snapshot.Stations[i] = StationSnapshot{
			Station: field.Station(i).String(),
			Team:    control.Team,
			Bypass:  m.stations[i].bypass,
			Enabled: control.Enabled,
			EStop:   control.EStop,
			AStop:   control.AStop,
			Link:    m.links[i],

			RefereeEStop: control.RefereeEStop,
			Buttons: ButtonSnapshot{
				Source:  m.setup.ButtonSources[i],
				Healthy: m.stations[i].buttonsHealthy,
			},
		}
	}
	if m.state == StateRunning {
		snapshot.Phase = m.timeline[m.phase].Name
	}

	if !reflect.DeepEqual(snapshot, a.lastComparable) {
		a.revision++
		a.lastComparable = snapshot
		copied := *snapshot
		snapshot = &copied
	} else {
		copied := *a.lastComparable
		snapshot = &copied
	}
	snapshot.Revision = a.revision
	snapshot.ServerTimeMs = now.UnixMilli()
	snapshot.SecondsRemaining = m.secondsRemaining()
	snapshot.PhaseSecondsRemaining = m.phaseSecondsRemaining()
	if m.state == StateRunning {
		snapshot.MatchTimeMs = m.elapsed.Milliseconds()
	}
	a.snapshot.Store(snapshot)
}

// Snapshot returns the latest published state without touching the control loop.
func (a *Arena) Snapshot() *Snapshot {
	return a.snapshot.Load()
}

func (a *Arena) do(ctx context.Context, apply func(now time.Time) error) error {
	cmd := command{apply: apply, reply: make(chan error, 1)}
	select {
	case a.commands <- cmd:
	case <-a.stopped:
		return context.Canceled
	case <-ctx.Done():
		return ctx.Err()
	}
	// Once accepted a command always runs, so an emergency stop is never lost to
	// a disconnecting client.
	return <-cmd.reply
}

// LoadMatch makes info the current match.
func (a *Arena) LoadMatch(ctx context.Context, info MatchInfo) error {
	return a.do(ctx, func(now time.Time) error {
		if err := a.m.loadMatch(info); err != nil {
			return err
		}
		a.m.matchResetUntil = now.Add(matchResetPulse)
		return nil
	})
}

// ResetNetwork programs the field network again for the loaded match.
func (a *Arena) ResetNetwork(ctx context.Context) error {
	return a.do(ctx, func(time.Time) error { return a.m.resetNetwork() })
}

// SetBypass changes a station's bypass.
func (a *Arena) SetBypass(ctx context.Context, station field.Station, bypass bool) error {
	return a.do(ctx, func(time.Time) error { return a.m.setBypass(station, bypass) })
}

// SetBypassAll bypasses every station.
func (a *Arena) SetBypassAll(ctx context.Context) error {
	return a.do(ctx, func(time.Time) error { return a.m.setBypassAll() })
}

// Start begins the match if every start condition holds.
func (a *Arena) Start(ctx context.Context) error {
	return a.do(ctx, func(now time.Time) error { return a.m.start(now) })
}

// Abort stops a running match without an emergency stop.
func (a *Arena) Abort(ctx context.Context) error {
	return a.do(ctx, func(time.Time) error { return a.m.abort() })
}

// Reset returns from post-match to the loaded match's pre-start.
func (a *Arena) Reset(ctx context.Context) error {
	return a.do(ctx, func(time.Time) error { return a.m.reset() })
}

// Unload clears the loaded match.
func (a *Arena) Unload(ctx context.Context) error {
	return a.do(ctx, func(time.Time) error { return a.m.unload() })
}

// SetFieldSetup changes the field hardware. During a match it applies once the
// match ends.
func (a *Arena) SetFieldSetup(ctx context.Context, setup FieldSetup) error {
	return a.do(ctx, func(time.Time) error {
		a.m.setFieldSetup(setup)
		return nil
	})
}

// SetFieldReset turns the request for field staff to reset the field on or off.
func (a *Arena) SetFieldReset(ctx context.Context, on bool) error {
	return a.do(ctx, func(time.Time) error { return a.m.setFieldReset(on) })
}

// SetFieldVolunteers turns the call for field staff to count the field on or off.
func (a *Arena) SetFieldVolunteers(ctx context.Context, on bool) error {
	return a.do(ctx, func(time.Time) error { return a.m.setFieldVolunteers(on) })
}

// SetGameData sets the message robots receive.
func (a *Arena) SetGameData(ctx context.Context, data string) error {
	return a.do(ctx, func(time.Time) error {
		a.m.setGameData(data)
		return nil
	})
}

// EStop latches one station's emergency stop from software.
func (a *Arena) EStop(ctx context.Context, station field.Station) error {
	return a.do(ctx, func(time.Time) error { return a.m.softEStop(station) })
}

// FieldEStop emergency-stops every robot and ends the match.
func (a *Arena) FieldEStop(ctx context.Context) error {
	return a.do(ctx, func(time.Time) error { return a.m.softFieldEStop() })
}

// SetStationStops reports the physical button levels at a station.
func (a *Arena) SetStationStops(ctx context.Context, station field.Station, eStop, aStop bool) error {
	return a.do(ctx, func(time.Time) error {
		a.m.setStationStops(station, eStop, aStop)
		return nil
	})
}

// SetFieldEStop reports the physical field emergency stop level.
func (a *Arena) SetFieldEStop(ctx context.Context, pressed bool) error {
	return a.do(ctx, func(time.Time) error {
		a.m.setFieldEStop(pressed)
		return nil
	})
}

// LoopDiagnostics is how regularly the control loop runs and how long a step takes.
type LoopDiagnostics struct {
	TickInterval diag.Summary `json:"tickInterval"`
	StepDuration diag.Summary `json:"stepDuration"`
	PeriodMs     float64      `json:"periodMs"`
}

// Diagnostics reports the control loop's timing. It does not touch the loop.
func (a *Arena) Diagnostics() LoopDiagnostics {
	return LoopDiagnostics{
		TickInterval: a.tickIntervals.Summary(),
		StepDuration: a.stepDurations.Summary(),
		PeriodMs:     float64(tickPeriod.Microseconds()) / 1000,
	}
}

// SetSeasonOutputs replaces the season's PLC outputs, such as hub motors and lights.
// The flow computes them from the score; the arena only writes them out.
func (a *Arena) SetSeasonOutputs(ctx context.Context, outputs map[string]bool) error {
	copied := maps.Clone(outputs)
	return a.do(ctx, func(time.Time) error {
		a.m.seasonOutputs = copied
		return nil
	})
}
