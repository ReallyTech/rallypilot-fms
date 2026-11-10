package telemetry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

// recordPlay records one play where team 254 in R1 loses its robot link once
// and its Driver Station reconnects, restarting the missed packet counter.
func recordPlay(t *testing.T, r *Recorder, m MatchRef, startedAt time.Time) {
	t.Helper()
	r.now = func() time.Time { return startedAt }
	r.BeginMatch(m)
	connected := field.Link{DS: true, Radio: true, Rio: true, Robot: true, BatteryVolts: 12.4, TripTimeMs: 3, MissedPackets: 10}
	samples := []field.Link{
		connected,
		{DS: true, Radio: true, Rio: true, Robot: false, BatteryVolts: 0, TripTimeMs: 9, MissedPackets: 14},
		{DS: true, Radio: true, Rio: true, Robot: true, BatteryVolts: 11.2, TripTimeMs: 25, MissedPackets: 20},
		{DS: false},
		{DS: true, Radio: true, Rio: true, Robot: true, BatteryVolts: 11.8, TripTimeMs: 4, MissedPackets: 2},
	}
	for index, link := range samples {
		timeMs := int64(index) * 500
		r.RecordStation(StationSample{
			MatchTimeMs: timeMs, Station: field.R1, Team: 254, Link: link,
			Auto: index < 2, Enabled: link.Robot, EStop: index == 4,
		})
		r.RecordStation(StationSample{MatchTimeMs: timeMs, Station: field.B3, Team: 1678, Link: connected, Enabled: true})
		r.RecordScore(ScoreSample{MatchTimeMs: timeMs, RedScore: index * 2, BlueScore: index})
	}
	r.EndMatch()
	r.flush(context.Background())
}

// A flush can run between a play's start and its first sample. It must write
// the start time alone and leave the recorder usable for the next play.
func TestFlushWithOnlyAStartTime(t *testing.T) {
	r := openTest(t, 10)
	ctx := context.Background()
	r.BeginMatch(MatchRef{"qm1", 1})
	r.flush(ctx)
	if stats := r.Stats(); stats.LastError != "" || stats.Buffered != 0 {
		t.Fatalf("stats after a start-only flush: %+v", stats)
	}
	r.RecordStation(StationSample{MatchTimeMs: 0, Station: field.R1, Team: 254})
	r.EndMatch()
	r.flush(ctx)
	done := make(chan struct{})
	go func() {
		r.BeginMatch(MatchRef{"qm2", 1})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("BeginMatch blocked after a start-only flush")
	}
	recordings, err := r.Recordings(ctx)
	if err != nil || len(recordings) != 1 || recordings[0].StartedAtMs == 0 {
		t.Fatalf("recordings %+v: %v", recordings, err)
	}
}

func TestRecordingsListPlaysWithTeamsAndStartTimes(t *testing.T) {
	r := openTest(t, 100)
	ctx := context.Background()
	start := time.UnixMilli(1_800_000_000_000)
	recordPlay(t, r, MatchRef{"qm1", 1}, start)
	recordPlay(t, r, MatchRef{"qm1", 2}, start.Add(10*time.Minute))

	recordings, err := r.Recordings(ctx)
	if err != nil || len(recordings) != 2 {
		t.Fatalf("recordings %+v: %v", recordings, err)
	}
	newest := recordings[0]
	if newest.PlayNumber != 2 || newest.StartedAtMs != start.Add(10*time.Minute).UnixMilli() || newest.DurationMs != 2000 {
		t.Errorf("newest play: %+v", newest)
	}
	if newest.Teams[field.R1] != 254 || newest.Teams[field.B3] != 1678 || newest.Teams[field.R2] != 0 {
		t.Errorf("teams: %v", newest.Teams)
	}
}

func TestPlayReturnsTracksAndScore(t *testing.T) {
	r := openTest(t, 100)
	ctx := context.Background()
	m := MatchRef{"qm3", 1}
	recordPlay(t, r, m, time.UnixMilli(1_800_000_000_000))

	log, err := r.Play(ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	red := log.Stations[field.R1]
	if red.Team != 254 || len(red.TimeMs) != 5 || red.BatteryVolts[2] != 11.2 || red.MissedPackets[4] != 2 {
		t.Fatalf("red track: %+v", red)
	}
	want := FlagDS | FlagRadio | FlagRio | FlagRobot | FlagAuto | FlagEnabled
	if red.Flags[0] != want {
		t.Errorf("first flags %b, want %b", red.Flags[0], want)
	}
	if red.Flags[4]&FlagEStop == 0 || red.Flags[3]&FlagDS != 0 {
		t.Errorf("e-stop and link flags: %b %b", red.Flags[4], red.Flags[3])
	}
	if log.Teams[field.B3] != 1678 || len(log.Stations[field.R2].TimeMs) != 0 {
		t.Errorf("other stations: %v", log.Teams)
	}
	if len(log.Score.Red) != 5 || log.Score.Red[4] != 8 || log.Score.Blue[4] != 4 {
		t.Errorf("score: %+v", log.Score)
	}
	if _, err := r.Play(ctx, MatchRef{"qm99", 1}); !errors.Is(err, ErrNoData) {
		t.Errorf("unknown play: %v", err)
	}
}

func TestTeamPlaysSummarizeConnection(t *testing.T) {
	r := openTest(t, 100)
	ctx := context.Background()
	start := time.UnixMilli(1_800_000_000_000)
	recordPlay(t, r, MatchRef{"qm1", 1}, start)
	recordPlay(t, r, MatchRef{"qm7", 1}, start.Add(time.Hour))

	plays, err := r.TeamPlays(ctx, 254)
	if err != nil || len(plays) != 2 {
		t.Fatalf("plays %+v: %v", plays, err)
	}
	summary := plays[0]
	if summary.Key != "qm7" || summary.Station != "R1" || summary.StartedAtMs != start.Add(time.Hour).UnixMilli() {
		t.Errorf("newest first: %+v", summary)
	}
	// 10 -> 14 -> 20 adds 10; the reconnect restarts at 2, which counts in full.
	if summary.MissedPackets != 12 {
		t.Errorf("missed packets %d", summary.MissedPackets)
	}
	if summary.MinBatteryVolts != 11.2 || summary.MaxTripTimeMs != 25 {
		t.Errorf("battery and trip: %+v", summary)
	}
	if summary.RobotDrops != 2 || summary.DSDrops != 1 || !summary.EStop || summary.AStop || summary.Bypass {
		t.Errorf("drops and stops: %+v", summary)
	}
	if none, err := r.TeamPlays(ctx, 9999); err != nil || len(none) != 0 {
		t.Errorf("unknown team: %v %v", none, err)
	}
}
