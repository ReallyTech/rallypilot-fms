package telemetry

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

func openTest(t *testing.T, capacity int) *Recorder {
	t.Helper()
	r, err := Open(context.Background(), Config{Path: filepath.Join(t.TempDir(), "telemetry#%.sqlite"), Capacity: capacity, FlushPeriod: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}
func waitWritten(t *testing.T, r *Recorder, n uint64) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if r.Stats().Written == n {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("stats: %+v", r.Stats())
		case <-tick.C:
		}
	}
}
func TestCycle(t *testing.T) {
	r := openTest(t, 10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	m := MatchRef{"qm12", 1}
	r.BeginMatch(m)
	r.RecordStation(StationSample{MatchTimeMs: 20, Station: field.B1, Team: 42})
	r.RecordStation(StationSample{MatchTimeMs: 10, Station: field.R1, Team: 123, Link: field.Link{DS: true, Radio: true, Rio: true, Robot: true, BatteryVolts: 12.5, TripTimeMs: 4, MissedPackets: 2, WrongStation: "R2"}, Auto: true, Enabled: true, EStop: true, AStop: true, Bypass: true})
	r.RecordScore(ScoreSample{10, 5, 7})
	r.EndMatch()
	waitWritten(t, r, 3)
	var b bytes.Buffer
	if err := r.WriteCSV(ctx, &b, m); err != nil {
		t.Fatal(err)
	}
	want := "match_time_ms,station,team,ds,radio,rio,robot,auto,enabled,estop,astop,bypass,battery_volts,trip_time_ms,missed_packets,wrong_station,ds_reported_valid,ds_reported_auto,ds_reported_teleop,ds_reported_enabled\n10,R1,123,1,1,1,1,1,1,1,1,1,12.5,4,2,R2,0,0,0,0\n20,B1,42,0,0,0,0,0,0,0,0,0,0,0,0,,0,0,0,0\n"
	if b.String() != want {
		t.Fatalf("CSV: %q", b.String())
	}
	b.Reset()
	if err := r.WriteScoreCSV(ctx, &b, m); err != nil {
		t.Fatal(err)
	}
	if b.String() != "match_time_ms,red_score,blue_score\n10,5,7\n" {
		t.Fatal(b.String())
	}
	recordings, err := r.Recordings(ctx)
	if err != nil || len(recordings) != 1 || recordings[0].Key != m.Key || recordings[0].PlayNumber != m.PlayNumber {
		t.Fatalf("recordings %v: %v", recordings, err)
	}
	cancel()
	<-done
}
func TestBoundedAndRetry(t *testing.T) {
	r := openTest(t, 3)
	r.RecordStation(StationSample{})
	if r.Stats().Buffered != 0 {
		t.Fatal("accepted before match")
	}
	m := MatchRef{"test-1", 1}
	r.BeginMatch(m)
	for i := 0; i < 100; i++ {
		r.RecordStation(StationSample{MatchTimeMs: int64(i)})
	}
	if s := r.Stats(); s.Buffered != 3 || s.Dropped != 97 {
		t.Fatal(s)
	}
	r.EndMatch()
	r.RecordScore(ScoreSample{})
	r.beforeWrite = func(context.Context) error { return errors.New("injected") }
	r.flush(context.Background())
	if s := r.Stats(); s.Buffered != 3 || s.LastError != "injected" {
		t.Fatal(s)
	}
	r.beforeWrite = nil
	r.flush(context.Background())
	if s := r.Stats(); s.Written != 3 || s.Buffered != 0 || s.LastError != "" {
		t.Fatal(s)
	}
	var b bytes.Buffer
	if err := r.WriteCSV(context.Background(), &b, m); err != nil {
		t.Fatal(err)
	}
	for _, ms := range []string{"97,R1", "98,R1", "99,R1"} {
		if !strings.Contains(b.String(), ms) {
			t.Fatal(b.String())
		}
	}
}
func TestStalledWriter(t *testing.T) {
	r := openTest(t, 16)
	r.BeginMatch(MatchRef{"qm1", 1})
	r.RecordStation(StationSample{})
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r.beforeWrite = func(ctx context.Context) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	go func() { r.flush(context.Background()); close(done) }()
	<-entered
	producers := make(chan struct{})
	go func() {
		for i := 0; i < 10000; i++ {
			r.RecordStation(StationSample{MatchTimeMs: int64(i)})
		}
		close(producers)
	}()
	select {
	case <-producers:
	case <-time.After(time.Second):
		close(release)
		<-done
		t.Fatal("producer blocked")
	}
	close(release)
	<-done
	r.beforeWrite = nil
	if s := r.Stats(); s.Buffered > 16 || s.Dropped != 9985 {
		t.Fatal(s)
	}
}
func TestReplayAndDelete(t *testing.T) {
	r := openTest(t, 10)
	ctx := context.Background()
	a, b := MatchRef{"qm1", 1}, MatchRef{"qm1", 2}
	for _, m := range []MatchRef{a, b} {
		r.BeginMatch(m)
		r.RecordStation(StationSample{})
		r.RecordScore(ScoreSample{})
		r.EndMatch()
		r.flush(ctx)
	}
	recordings, err := r.Recordings(ctx)
	if err != nil || len(recordings) != 2 || recordings[0].PlayNumber != b.PlayNumber {
		t.Fatalf("%v %v", recordings, err)
	}
	if err := r.DeleteMatch(ctx, a); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := r.WriteCSV(ctx, &out, a); !errors.Is(err, ErrNoData) {
		t.Fatal(err)
	}
	if err := r.WriteScoreCSV(ctx, &out, a); !errors.Is(err, ErrNoData) {
		t.Fatal(err)
	}
	if err := r.WriteCSV(ctx, &out, b); err != nil {
		t.Fatal(err)
	}
	if recordings, _ := r.Recordings(ctx); len(recordings) != 1 {
		t.Fatalf("deleted play still listed: %v", recordings)
	}
	var plays int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM plays`).Scan(&plays); err != nil || plays != 1 {
		t.Fatalf("start times after delete: %d %v", plays, err)
	}
}
func TestCancelFlush(t *testing.T) {
	r := openTest(t, 10)
	r.BeginMatch(MatchRef{"test-1", 0})
	r.RecordStation(StationSample{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.Run(ctx)
	if s := r.Stats(); s.Written != 1 || s.Buffered != 0 {
		t.Fatal(s)
	}
}
func TestMissingParent(t *testing.T) {
	r, err := Open(context.Background(), Config{Path: filepath.Join(t.TempDir(), "missing", "db")})
	if err == nil {
		r.Close()
		t.Fatal("missing parent accepted")
	}
}
func BenchmarkRecordStation(b *testing.B) {
	r := &Recorder{ring: make([]entry, 3600), wake: make(chan struct{}, 1), accepting: true}
	s := StationSample{Station: field.R1, Team: 123}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.RecordStation(s)
	}
}

func TestOldSchemaDSReported(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.sqlite")
	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.Exec(
		"CREATE TABLE samples (id INTEGER PRIMARY KEY, match_key TEXT, play INTEGER, kind INTEGER, time_ms INTEGER, station INTEGER, team INTEGER, ds INTEGER, radio INTEGER, rio INTEGER, robot INTEGER, auto INTEGER, enabled INTEGER, estop INTEGER, astop INTEGER, bypass INTEGER, battery REAL, trip INTEGER, missed INTEGER, wrong TEXT, red INTEGER, blue INTEGER)")
	if err != nil {
		t.Fatal(err)
	}
	database.Close()
	recorder, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer recorder.Close()
	match := MatchRef{Key: "old", PlayNumber: 1}
	recorder.BeginMatch(match)
	recorder.RecordStation(StationSample{Link: field.Link{
		DSReported: field.DSReported{Valid: true, Auto: true, Teleop: true, Enabled: true},
	}})
	recorder.flush(ctx)
	var output bytes.Buffer
	if err := recorder.WriteCSV(ctx, &output, match); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "ds_reported_enabled") || !strings.HasSuffix(output.String(), ",1,1,1,1\n") {
		t.Fatal(output.String())
	}
}

func TestLastPlayCountsUnwrittenAndStoredPlays(t *testing.T) {
	r := openTest(t, 16)
	ctx := context.Background()
	if got, err := r.LastPlay(ctx, "qm1"); err != nil || got != 0 {
		t.Fatalf("before any play = %d, %v", got, err)
	}
	r.BeginMatch(MatchRef{"qm1", 1})
	r.EndMatch()
	if got, err := r.LastPlay(ctx, "qm1"); err != nil || got != 1 {
		t.Fatalf("before the flush = %d, %v", got, err)
	}
	r.flush(ctx)
	r.BeginMatch(MatchRef{"qm2", 1})
	r.flush(ctx)
	if got, err := r.LastPlay(ctx, "qm1"); err != nil || got != 1 {
		t.Fatalf("after the flush = %d, %v", got, err)
	}
	if got, err := r.LastPlay(ctx, "qm3"); err != nil || got != 0 {
		t.Fatalf("another match = %d, %v", got, err)
	}
}
