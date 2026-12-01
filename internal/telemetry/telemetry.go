// Package telemetry keeps diagnostic storage outside the match control loop.
package telemetry

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	_ "modernc.org/sqlite"
)

// MatchRef identifies one play of a match.
type MatchRef struct {
	Key        string
	PlayNumber int
}

// StationSample is one station's state at a moment in a match.
type StationSample struct {
	MatchTimeMs                         int64
	Station                             field.Station
	Team                                int
	Link                                field.Link
	Auto, Enabled, EStop, AStop, Bypass bool
}

// ScoreSample is the score at a moment in a match.
type ScoreSample struct {
	MatchTimeMs         int64
	RedScore, BlueScore int
}

// Config configures a Recorder.
type Config struct {
	Path        string
	Log         *slog.Logger
	FlushPeriod time.Duration
	Capacity    int
}

// Stats reports the Recorder's health.
type Stats struct {
	Dropped   uint64 `json:"dropped"`
	Written   uint64 `json:"written"`
	LastError string `json:"lastError"`
	Buffered  int    `json:"buffered"`
}

// ErrNoData means a match has no recorded samples.
var ErrNoData = errors.New("telemetry: no data")

// playStart records when a play began, by the wall clock, for the match log list.
type playStart struct {
	match       MatchRef
	startedAtMs int64
}

type entry struct {
	seq     uint64
	match   MatchRef
	station StationSample
	score   ScoreSample
	isScore bool
}

// Recorder buffers samples in memory and writes them to SQLite in the background.
type Recorder struct {
	db                    *sql.DB
	log                   *slog.Logger
	period                time.Duration
	mu                    sync.Mutex
	ring                  []entry
	head, count           int
	seq                   uint64
	match                 MatchRef
	accepting, stopped    bool
	stats                 Stats
	dropBurst, dropNotice bool
	wake                  chan struct{}
	stop                  chan struct{}
	runOnce               sync.Once
	closeOnce             sync.Once
	closeErr              error
	flushMu               sync.Mutex
	closed                bool
	batch                 []entry
	// pendingStarts holds play start times not yet written; they go out with the next flush.
	pendingStarts []playStart
	failed        bool
	now           func() time.Time
	// Tests can stall or reject a transaction without depending on disk timing.
	beforeWrite func(context.Context) error
}

// Open opens the telemetry database, creating its table if needed.
func Open(ctx context.Context, cfg Config) (*Recorder, error) {
	if cfg.Capacity <= 0 {
		cfg.Capacity = 3600
	}
	if cfg.FlushPeriod <= 0 {
		cfg.FlushPeriod = 2 * time.Second
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if cfg.Path == "" {
		return nil, errors.New("telemetry: empty database path")
	}
	escape := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")
	dsn := "file:" + escape.Replace(filepath.ToSlash(cfg.Path)) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(FULL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS samples (
 id INTEGER PRIMARY KEY, match_key TEXT NOT NULL, play INTEGER NOT NULL,
 kind INTEGER NOT NULL, time_ms INTEGER NOT NULL, station INTEGER, team INTEGER,
 ds INTEGER, radio INTEGER, rio INTEGER, robot INTEGER, auto INTEGER, enabled INTEGER,
 estop INTEGER, astop INTEGER, bypass INTEGER, battery REAL, trip INTEGER, missed INTEGER,
 wrong TEXT, ds_valid INTEGER NOT NULL DEFAULT 0, ds_auto INTEGER NOT NULL DEFAULT 0,
 ds_teleop INTEGER NOT NULL DEFAULT 0, ds_enabled INTEGER NOT NULL DEFAULT 0, red INTEGER, blue INTEGER);
 CREATE INDEX IF NOT EXISTS samples_match ON samples(match_key, play, kind, time_ms, station);
 CREATE INDEX IF NOT EXISTS samples_team ON samples(team, kind);
 CREATE TABLE IF NOT EXISTS plays (
 match_key TEXT NOT NULL, play INTEGER NOT NULL, started_at INTEGER NOT NULL,
 PRIMARY KEY (match_key, play));`)
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateDSReported(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return &Recorder{
		db:     db,
		log:    cfg.Log,
		period: cfg.FlushPeriod,
		ring:   make([]entry, cfg.Capacity),
		batch:  make([]entry, 0, cfg.Capacity),
		wake:   make(chan struct{}, 1),
		stop:   make(chan struct{}),
		now:    time.Now,
	}, nil
}

// BeginMatch makes later samples belong to m and notes when it started.
func (r *Recorder) BeginMatch(m MatchRef) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.stopped {
		r.match = m
		r.accepting = true
		r.pendingStarts = append(r.pendingStarts, playStart{match: m, startedAtMs: r.now().UnixMilli()})
	}
}

// LastPlay is the highest play of the match that began recording, or 0. A play
// whose result was discarded still has its telemetry, so a replay must not reuse
// its number.
func (r *Recorder) LastPlay(ctx context.Context, key string) (int, error) {
	r.mu.Lock()
	last := 0
	if r.match.Key == key {
		last = r.match.PlayNumber
	}
	for _, start := range r.pendingStarts {
		if start.match.Key == key {
			last = max(last, start.match.PlayNumber)
		}
	}
	r.mu.Unlock()
	var stored sql.NullInt64
	if err := r.db.QueryRowContext(ctx, `SELECT MAX(play) FROM plays WHERE match_key = ?`, key).Scan(&stored); err != nil {
		return 0, err
	}
	return max(last, int(stored.Int64)), nil
}

// EndMatch stops accepting samples and requests a flush without blocking.
func (r *Recorder) EndMatch() {
	r.mu.Lock()
	r.accepting = false
	r.mu.Unlock()
	r.signal()
}

func (r *Recorder) signal() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// RecordStation buffers a sample. It never blocks on disk, so it is safe from the control loop.
func (r *Recorder) RecordStation(s StationSample) {
	if s.Station < 0 || int(s.Station) >= field.NumStations {
		return
	}
	r.record(entry{station: s})
}

// RecordScore buffers a score sample under the same guarantee as RecordStation.
func (r *Recorder) RecordScore(s ScoreSample) { r.record(entry{score: s, isScore: true}) }

func (r *Recorder) record(e entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.accepting {
		return
	}
	r.seq++
	e.seq = r.seq
	e.match = r.match
	if r.count == len(r.ring) {
		r.head = (r.head + 1) % len(r.ring)
		r.count--
		r.stats.Dropped++
		if !r.dropBurst {
			r.dropNotice = true
			r.dropBurst = true
			r.signal()
		}
	}
	r.ring[(r.head+r.count)%len(r.ring)] = e
	r.count++
}

// Stats returns current counters.
func (r *Recorder) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.stats
	s.Buffered = r.count
	return s
}

// Run flushes periodically until ctx ends, then flushes once more.
func (r *Recorder) Run(ctx context.Context) {
	r.runOnce.Do(func() {
		ticker := time.NewTicker(r.period)
		defer ticker.Stop()
		defer r.finalFlush()
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.stop:
				return
			case <-ticker.C:
				r.flush(ctx)
			case <-r.wake:
				r.flush(ctx)
			}
		}
	})
}

func (r *Recorder) finalFlush() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r.flush(ctx)
}

// Close flushes what remains and closes the database.
func (r *Recorder) Close() error {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.accepting = false
		r.stopped = true
		r.mu.Unlock()
		close(r.stop)
		r.finalFlush()
		r.flushMu.Lock()
		defer r.flushMu.Unlock()
		r.closed = true
		r.closeErr = r.db.Close()
	})
	return r.closeErr
}

func (r *Recorder) flush(ctx context.Context) {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	if r.closed {
		return
	}
	r.mu.Lock()
	r.batch = r.batch[:r.count]
	for i := range r.batch {
		r.batch[i] = r.ring[(r.head+i)%len(r.ring)]
	}
	notice := r.dropNotice
	r.dropNotice = false
	starts := slices.Clone(r.pendingStarts)
	r.mu.Unlock()
	if notice {
		r.log.Warn("telemetry buffer overflow; oldest samples dropped")
	}
	if len(r.batch) == 0 && len(starts) == 0 {
		return
	}
	err := r.write(ctx, r.batch, starts)
	r.mu.Lock()
	if err != nil {
		r.stats.LastError = err.Error()
	} else {
		// Starts added during the write stay pending for the next flush.
		r.pendingStarts = r.pendingStarts[len(starts):]
		// A flush can carry only a start time, before the play's first sample.
		if len(r.batch) > 0 {
			last := r.batch[len(r.batch)-1].seq
			for r.count > 0 && r.ring[r.head].seq <= last {
				r.ring[r.head] = entry{}
				r.head = (r.head + 1) % len(r.ring)
				r.count--
			}
		}
		r.stats.Written += uint64(len(r.batch))
		r.stats.LastError = ""
		r.dropBurst = false
	}
	r.mu.Unlock()
	if err != nil && !r.failed {
		r.log.Error("telemetry write failed", "error", err)
	}
	r.failed = err != nil
	// Match keys and link strings must not remain alive in the scratch buffer.
	clear(r.batch)
}

func (r *Recorder) write(ctx context.Context, batch []entry, starts []playStart) error {
	if r.beforeWrite != nil {
		if err := r.beforeWrite(ctx); err != nil {
			return err
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, start := range starts {
		// A play restarted under the same key keeps its latest start time.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO plays(match_key, play, started_at) VALUES(?, ?, ?)
			 ON CONFLICT(match_key, play) DO UPDATE SET started_at = excluded.started_at`,
			start.match.Key, start.match.PlayNumber, start.startedAtMs); err != nil {
			return err
		}
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO samples(
 match_key,play,kind,time_ms,station,team,ds,radio,rio,robot,auto,enabled,
 estop,astop,bypass,battery,trip,missed,wrong,ds_valid,ds_auto,ds_teleop,ds_enabled,red,blue)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range batch {
		station := item.station
		timeMs := station.MatchTimeMs
		kind := 0
		if item.isScore {
			kind = 1
			timeMs = item.score.MatchTimeMs
		}
		_, err = stmt.ExecContext(ctx, item.match.Key, item.match.PlayNumber, kind, timeMs, station.Station, station.Team, station.Link.DS, station.Link.Radio, station.Link.Rio, station.Link.Robot, station.Auto, station.Enabled, station.EStop, station.AStop, station.Bypass, station.Link.BatteryVolts, station.Link.TripTimeMs, station.Link.MissedPackets, station.Link.WrongStation,
			station.Link.DSReported.Valid, station.Link.DSReported.Auto,
			station.Link.DSReported.Teleop, station.Link.DSReported.Enabled,
			item.score.RedScore, item.score.BlueScore)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// WriteCSV exports one play's station samples.
func (r *Recorder) WriteCSV(ctx context.Context, w io.Writer, m MatchRef) error {
	return r.csv(ctx, w, m, false)
}

// WriteScoreCSV exports one play's score samples.
func (r *Recorder) WriteScoreCSV(ctx context.Context, w io.Writer, m MatchRef) error {
	return r.csv(ctx, w, m, true)
}

func (r *Recorder) csv(ctx context.Context, w io.Writer, m MatchRef, score bool) error {
	columns := "time_ms,station,team,ds,radio,rio,robot,auto,enabled,estop,astop,bypass,battery,trip,missed,wrong,ds_valid,ds_auto,ds_teleop,ds_enabled"
	header := "match_time_ms,station,team,ds,radio,rio,robot,auto,enabled,estop,astop,bypass,battery_volts,trip_time_ms,missed_packets,wrong_station,ds_reported_valid,ds_reported_auto,ds_reported_teleop,ds_reported_enabled"
	kind := 0
	if score {
		kind = 1
		columns = "time_ms,red,blue"
		header = "match_time_ms,red_score,blue_score"
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+columns+" FROM samples WHERE match_key=? AND play=? AND kind=? ORDER BY time_ms,station,id", m.Key, m.PlayNumber, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return ErrNoData
	}
	writer := csv.NewWriter(w)
	if err := writer.Write(strings.Split(header, ",")); err != nil {
		return err
	}
	for {
		values := make([]any, len(strings.Split(columns, ",")))
		dest := make([]any, len(values))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		record := make([]string, len(values))
		for i, v := range values {
			switch typed := v.(type) {
			case int64:
				record[i] = strconv.FormatInt(typed, 10)
			case float64:
				record[i] = strconv.FormatFloat(typed, 'f', -1, 64)
			case string:
				record[i] = typed
			case []byte:
				record[i] = string(typed)
			}
		}
		if !score {
			record[1] = field.Station(values[1].(int64)).String()
		}
		if err := writer.Write(record); err != nil {
			return err
		}
		if !rows.Next() {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	writer.Flush()
	return writer.Error()
}

// DeleteMatch removes one play's samples, stored or still buffered.
func (r *Recorder) DeleteMatch(ctx context.Context, m MatchRef) error {
	// Serialize with flush so a completed deletion cannot be undone by an old batch.
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	_, err := r.db.ExecContext(ctx, `DELETE FROM samples WHERE match_key=? AND play=?`, m.Key, m.PlayNumber)
	if err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM plays WHERE match_key=? AND play=?`, m.Key, m.PlayNumber); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pendingStarts = slices.DeleteFunc(r.pendingStarts, func(start playStart) bool { return start.match == m })
	n := 0
	for i := 0; i < r.count; i++ {
		e := r.ring[(r.head+i)%len(r.ring)]
		if e.match != m {
			r.ring[(r.head+n)%len(r.ring)] = e
			n++
		}
	}
	for i := n; i < r.count; i++ {
		r.ring[(r.head+i)%len(r.ring)] = entry{}
	}
	r.count = n
	return nil
}

// Historical samples default to invalid because no DS report was recorded.
func migrateDSReported(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(samples)")
	if err != nil {
		return err
	}
	columns := map[string]bool{}
	for rows.Next() {
		var index, required, primaryKey int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&index, &name, &kind, &required, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, name := range []string{"ds_valid", "ds_auto", "ds_teleop", "ds_enabled"} {
		if !columns[name] {
			if _, err := db.ExecContext(ctx, "ALTER TABLE samples ADD COLUMN "+name+" INTEGER NOT NULL DEFAULT 0"); err != nil {
				return err
			}
		}
	}
	return nil
}
