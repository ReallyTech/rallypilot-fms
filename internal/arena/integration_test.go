package arena

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/ds"
	"github.com/penguin04172/rallypilot-fms/internal/ds/dssim"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

var fastTimeline = season.Timeline{
	{Name: "auto", Kind: season.PhaseAuto, Duration: 300 * time.Millisecond},
	{Name: "pause", Kind: season.PhasePause, Duration: 200 * time.Millisecond},
	{Name: "teleop", Kind: season.PhaseTeleop, Duration: 300 * time.Millisecond},
}

type rig struct {
	arena *Arena
	sims  [field.NumStations]*dssim.Sim
}

// newRig runs a real DS server and six simulators over loopback sockets.
func newRig(t *testing.T, network Network) *rig {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	server := ds.NewServer(ds.Config{BindIP: "127.0.0.1", SendPeriod: 20 * time.Millisecond})

	var wg sync.WaitGroup
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	wg.Go(func() { server.Run(ctx) })

	var tcpAddr, udpAddr net.Addr
	waitFor(t, "DS service to bind", func() bool {
		tcpAddr, udpAddr = server.Addresses()
		return tcpAddr != nil
	})

	a := New(slog.New(slog.DiscardHandler), server, network, fastTimeline)
	wg.Go(func() { a.Run(ctx) })

	r := &rig{arena: a}
	for i, team := range testTeams {
		r.sims[i] = dssim.New(dssim.Config{Team: team, TCPAddr: tcpAddr.String(), StatusAddr: udpAddr.String()})
		wg.Go(func() { r.sims[i].Run(ctx) })
	}
	return r
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *rig) loadAndPrestart(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := r.arena.LoadMatch(ctx, MatchInfo{Type: field.MatchQualification, Number: 12, Teams: testTeams}); err != nil {
		t.Fatal(err)
	}
	if err := r.arena.Prestart(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "field to be ready", func() bool { return r.arena.Snapshot().CanStart })
}

func TestFullMatchOverRealSockets(t *testing.T) {
	r := newRig(t, NoNetwork{})
	r.loadAndPrestart(t)

	for i, sim := range r.sims {
		status, station, ok := sim.Assignment()
		if !ok || status != 0 || station != i {
			t.Errorf("sim %d: status=%d station=%d ok=%v", i, status, station, ok)
		}
		link := r.arena.Snapshot().Stations[i].Link
		if !link.Robot || link.BatteryVolts != 12.5 || link.TripTimeMs != 5 {
			t.Errorf("station %d link = %+v", i, link)
		}
	}

	if err := r.arena.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "match to end", func() bool { return r.arena.Snapshot().State == StatePostMatch })
	waitFor(t, "disable to reach robots", func() bool {
		for _, sim := range r.sims {
			if control, ok := sim.Last(); !ok || control.Enabled {
				return false
			}
		}
		return true
	})

	for i, sim := range r.sims {
		control, _ := sim.Last()
		if control.Station != i || control.MatchType != 2 || control.MatchNumber != 12 {
			t.Errorf("sim %d: %+v", i, control)
		}
		// The robot must see auto enabled, then disabled, then teleop enabled, then disabled.
		var sequence []string
		for _, entry := range sim.History() {
			switch {
			case entry.Enabled && entry.Auto:
				sequence = append(sequence, "auto")
			case entry.Enabled:
				sequence = append(sequence, "teleop")
			default:
				sequence = append(sequence, "off")
			}
		}
		want := []string{"off", "auto", "off", "teleop", "off"}
		if len(sequence) != len(want) {
			t.Fatalf("sim %d sequence = %v", i, sequence)
		}
		for j := range want {
			if sequence[j] != want[j] {
				t.Fatalf("sim %d sequence = %v", i, sequence)
			}
		}
	}
}

func TestAbortReachesRobotsPromptly(t *testing.T) {
	r := newRig(t, NoNetwork{})
	r.loadAndPrestart(t)
	ctx := context.Background()
	if err := r.arena.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "robots to enable", func() bool {
		control, ok := r.sims[0].Last()
		return ok && control.Enabled
	})
	if err := r.arena.Abort(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "robots to disable", func() bool {
		control, _ := r.sims[0].Last()
		return !control.Enabled
	})
	if snapshot := r.arena.Snapshot(); !snapshot.Aborted || snapshot.State != StatePostMatch {
		t.Errorf("snapshot: aborted=%v state=%s", snapshot.Aborted, snapshot.State)
	}
}

func TestRobotLossBlocksStartUntilBypassed(t *testing.T) {
	r := newRig(t, NoNetwork{})
	r.loadAndPrestart(t)
	ctx := context.Background()

	r.sims[field.B3].SetRobotLinked(false)
	waitFor(t, "lost robot to block start", func() bool { return !r.arena.Snapshot().CanStart })

	var blockedErr *BlockedError
	if err := r.arena.Start(ctx); !errors.As(err, &blockedErr) {
		t.Fatalf("start = %v", err)
	}
	if err := r.arena.SetBypass(ctx, field.B3, true); err != nil {
		t.Fatal(err)
	}
	if err := r.arena.Start(ctx); err != nil {
		t.Fatalf("start with bypass: %v", err)
	}
}

func TestTeamConnectedEarlyIsAcceptedWhenMatchLoads(t *testing.T) {
	r := newRig(t, NoNetwork{})
	waitFor(t, "early team to be rejected", func() bool {
		status, _, ok := r.sims[0].Assignment()
		return ok && status == 2
	})
	r.loadAndPrestart(t)
	if status, _, _ := r.sims[0].Assignment(); status != 0 {
		t.Errorf("status after load = %d", status)
	}
}

func TestTeamsNotInNewMatchLoseTheirStation(t *testing.T) {
	r := newRig(t, NoNetwork{})
	r.loadAndPrestart(t)
	ctx := context.Background()
	if err := r.arena.CancelPrestart(ctx); err != nil {
		t.Fatal(err)
	}
	swapped := testTeams
	swapped[field.R1], swapped[field.R2] = swapped[field.R2], swapped[field.R1]
	swapped[field.B3] = 9999
	if err := r.arena.LoadMatch(ctx, MatchInfo{Type: field.MatchPractice, Number: 1, Teams: swapped}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "teams to reconnect in new stations", func() bool {
		_, station0, _ := r.sims[field.R1].Assignment()
		_, station1, _ := r.sims[field.R2].Assignment()
		return station0 == int(field.R2) && station1 == int(field.R1)
	})
	waitFor(t, "removed team to be rejected", func() bool {
		status, _, _ := r.sims[field.B3].Assignment()
		return status == 2
	})
	if link := r.arena.Snapshot().Stations[field.B3].Link; link.DS {
		t.Errorf("station B3 still linked: %+v", link)
	}
}

type blockingNetwork struct{ release chan error }

func (n blockingNetwork) Configure(ctx context.Context, _ [field.NumStations]int) error {
	select {
	case err := <-n.release:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestSlowNetworkDoesNotStallControlLoop(t *testing.T) {
	network := blockingNetwork{release: make(chan error, 1)}
	r := newRig(t, network)
	ctx := context.Background()
	if err := r.arena.LoadMatch(ctx, MatchInfo{Type: field.MatchTest, Teams: testTeams}); err != nil {
		t.Fatal(err)
	}
	if err := r.arena.Prestart(ctx); err != nil {
		t.Fatal(err)
	}

	before := r.arena.Snapshot().ServerTimeMs
	waitFor(t, "loop to keep publishing during Prestart", func() bool {
		snapshot := r.arena.Snapshot()
		return snapshot.State == StatePrestarting && snapshot.ServerTimeMs > before+50
	})
	// Commands still run promptly while the network call hangs.
	quick, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := r.arena.SetBypass(quick, field.R1, true); err != nil {
		t.Fatalf("command during Prestart: %v", err)
	}

	network.release <- errors.New("router unreachable")
	waitFor(t, "network failure to surface", func() bool {
		snapshot := r.arena.Snapshot()
		return snapshot.State == StatePreStart && snapshot.NetworkError == "router unreachable"
	})
}

func TestCancelledPrestartCancelsNetworkCall(t *testing.T) {
	network := blockingNetwork{release: make(chan error)}
	r := newRig(t, network)
	ctx := context.Background()
	if err := r.arena.LoadMatch(ctx, MatchInfo{Type: field.MatchTest, Teams: testTeams}); err != nil {
		t.Fatal(err)
	}
	if err := r.arena.Prestart(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.arena.CancelPrestart(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "state to return", func() bool { return r.arena.Snapshot().State == StatePreStart })
	time.Sleep(50 * time.Millisecond)
	if snapshot := r.arena.Snapshot(); snapshot.NetworkError != "" {
		t.Errorf("cancelling must not report a failure: %q", snapshot.NetworkError)
	}
}

func TestShutdownDisablesRobots(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	recorder := &recordingDS{}
	a := New(slog.New(slog.DiscardHandler), recorder, NoNetwork{}, fastTimeline)
	done := make(chan struct{})
	go func() {
		a.Run(ctx)
		close(done)
	}()

	if err := a.LoadMatch(ctx, MatchInfo{Type: field.MatchTest, Teams: testTeams}); err != nil {
		t.Fatal(err)
	}
	if err := a.Prestart(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ready", func() bool { return a.Snapshot().CanStart })
	if err := a.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "enable", func() bool { return recorder.last().Stations[0].Enabled })
	cancel()
	<-done
	for i, control := range recorder.last().Stations {
		if control.Enabled {
			t.Errorf("station %d still enabled after shutdown", i)
		}
	}
}

type recordingDS struct {
	mu    sync.Mutex
	frame field.Frame
}

func (d *recordingDS) Update(frame field.Frame, _ bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.frame = frame
}

func (d *recordingDS) last() field.Frame {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.frame
}

func (d *recordingDS) Links() [field.NumStations]field.Link { return allLinked() }

func (d *recordingDS) Status() field.ServiceStatus { return field.ServiceStatus{Ready: true} }
