package publish

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
)

// Timing of the worker. A failed send is retried after retryDelayMin, doubling up
// to retryDelayMax, so a site that is down is not hammered.
const (
	pollPeriod    = time.Second
	sendTimeout   = 30 * time.Second
	retryDelayMin = 2 * time.Second
	retryDelayMax = time.Minute
)

// Changes says which sections changed since a target was last up to date.
type Changes map[event.Section]bool

// Has reports whether a section changed.
func (c Changes) Has(section event.Section) bool { return c[section] }

// everything marks every section as changed.
func everything() Changes {
	all := Changes{}
	for _, section := range event.AllSections {
		all[section] = true
	}
	return all
}

// Attempt is what a Target gets for one send.
type Attempt struct {
	// Changes lists the sections that changed; every section when everything must
	// be sent again, such as the first send or after settings change.
	Changes Changes
	// LastRevision is the revision of the last successful send, or zero.
	LastRevision int64
	// Memory is what the target returned from its last successful send, or nil.
	Memory json.RawMessage
}

// Outcome is what a Target reports after a successful send.
type Outcome struct {
	// Revision identifies what was sent, shown to operators. It must grow.
	Revision int64
	// Memory replaces the target's saved memory; nil keeps the old one.
	Memory json.RawMessage
}

// Target is one external site.
type Target interface {
	// Publish brings the site up to date with doc. It must not block for long;
	// the worker gives it a deadline through ctx.
	Publish(ctx context.Context, doc Document, attempt Attempt) (Outcome, error)
	// Test checks the connection and credentials without changing what the site
	// shows, and returns a short description for the operator.
	Test(ctx context.Context, doc Document) (string, error)
}

// NewTarget builds a target from the current settings.
type NewTarget func(Settings) Target

// stopError marks a failure that retrying cannot fix, such as a rejected key.
type stopError struct{ err error }

func (e stopError) Error() string { return e.err.Error() }
func (e stopError) Unwrap() error { return e.err }

// Stop wraps an error that retrying cannot fix. The worker then waits for the
// operator: new settings, a new change, or a request to send everything again.
func Stop(err error) error { return stopError{err} }

// IsStop reports whether err came from Stop.
func IsStop(err error) bool { return errors.As(err, new(stopError)) }

// TargetStatus is one site's upload state, for the operator.
type TargetStatus struct {
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	Pending       bool   `json:"pending"`
	Stopped       bool   `json:"stopped"`
	LastAttemptAt int64  `json:"lastAttemptAt"`
	LastSuccessAt int64  `json:"lastSuccessAt"`
	LastRevision  int64  `json:"lastRevision"`
	LastError     string `json:"lastError,omitempty"`
	// NextAttemptAt is when a failed send is retried, zero when none is waiting.
	NextAttemptAt int64 `json:"nextAttemptAt,omitempty"`
	// BehindMatches counts the matches with changes this target has not taken yet.
	BehindMatches int `json:"behindMatches,omitempty"`
}

// Config holds a Worker's dependencies.
type Config struct {
	DB  *sql.DB
	Log *slog.Logger
	// Targets builds each site's client by target name.
	Targets map[string]NewTarget
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Worker sends the published document to every enabled target. Uploads never
// block match control: Post only writes an outbox row, and the worker notices it.
type Worker struct {
	cfg Config

	mu sync.Mutex
	// retries holds the backoff of targets whose last send failed.
	retries map[string]retry
	// resendAll holds targets that must be sent everything on their next send.
	resendAll map[string]bool
	wake      chan struct{}
}

type retry struct {
	delay time.Duration
	at    time.Time
}

// NewWorker returns a Worker. Call Run to start it.
func NewWorker(cfg Config) *Worker {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Worker{cfg: cfg, retries: map[string]retry{}, resendAll: map[string]bool{}, wake: make(chan struct{}, 1)}
}

// Run sends until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(pollPeriod)
	defer ticker.Stop()
	for {
		w.sendDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.wake:
		}
	}
}

func (w *Worker) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// SendAll sends everything to a target again, also after a stopping error.
func (w *Worker) SendAll(name string) error {
	if _, ok := w.cfg.Targets[name]; !ok {
		return fmt.Errorf("%w: unknown target %q", event.ErrNotFound, name)
	}
	w.mu.Lock()
	w.resendAll[name] = true
	delete(w.retries, name)
	w.mu.Unlock()
	w.poke()
	return nil
}

// Settings returns the stored publishing settings, secrets included.
func (w *Worker) Settings(ctx context.Context) (Settings, error) {
	return LoadSettings(ctx, w.cfg.DB)
}

// SaveSettings stores new settings and sends everything again with them.
func (w *Worker) SaveSettings(ctx context.Context, settings Settings) error {
	if err := SaveSettings(ctx, w.cfg.DB, settings); err != nil {
		return err
	}
	w.SettingsChanged()
	return nil
}

// Preview returns the document the targets would be sent now.
func (w *Worker) Preview(ctx context.Context) (Document, error) {
	return Build(ctx, w.cfg.DB)
}

// SettingsChanged sends everything to every target again with the new settings.
func (w *Worker) SettingsChanged() {
	w.mu.Lock()
	for name := range w.cfg.Targets {
		w.resendAll[name] = true
	}
	w.retries = map[string]retry{}
	w.mu.Unlock()
	w.poke()
}

// Test checks one target's connection, with the saved settings or, when given,
// unsaved ones such as a form before it is saved.
func (w *Worker) Test(ctx context.Context, name string, unsaved *Settings) (string, error) {
	newTarget, ok := w.cfg.Targets[name]
	if !ok {
		return "", fmt.Errorf("%w: unknown target %q", event.ErrNotFound, name)
	}
	settings, err := LoadSettings(ctx, w.cfg.DB)
	if err != nil {
		return "", err
	}
	if unsaved != nil {
		settings = *unsaved
	}
	doc, err := Build(ctx, w.cfg.DB)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	return newTarget(settings).Test(ctx, doc)
}

// Status reports every target.
func (w *Worker) Status(ctx context.Context) ([]TargetStatus, error) {
	settings, err := LoadSettings(ctx, w.cfg.DB)
	if err != nil {
		return nil, err
	}
	latest, err := latestOutboxID(ctx, w.cfg.DB)
	if err != nil {
		return nil, err
	}
	statuses := []TargetStatus{}
	for _, name := range []string{TargetScoreboard, TargetTBA} {
		if _, ok := w.cfg.Targets[name]; !ok {
			continue
		}
		row, err := loadTargetRow(ctx, w.cfg.DB, name)
		if err != nil {
			return nil, err
		}
		w.mu.Lock()
		resend := w.resendAll[name]
		retryAt := w.retries[name].at
		w.mu.Unlock()
		status := TargetStatus{
			Name: name, Enabled: enabled(name, settings), Pending: resend || latest > row.ackedOutboxID,
			Stopped: row.stopped, LastAttemptAt: row.lastAttemptAt, LastSuccessAt: row.lastSuccessAt,
			LastRevision: row.lastRevision, LastError: row.lastError,
		}
		if !retryAt.IsZero() {
			status.NextAttemptAt = retryAt.Unix()
		}
		if latest > row.ackedOutboxID {
			if status.BehindMatches, err = matchesSince(ctx, w.cfg.DB, row.ackedOutboxID); err != nil {
				return nil, err
			}
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

func enabled(name string, settings Settings) bool {
	switch name {
	case TargetScoreboard:
		return settings.Scoreboard.Enabled
	case TargetTBA:
		return settings.TBA.Enabled
	}
	return false
}

// sendDue sends to every enabled target that is behind and not waiting to retry.
func (w *Worker) sendDue(ctx context.Context) {
	settings, err := LoadSettings(ctx, w.cfg.DB)
	if err != nil {
		w.cfg.Log.Error("load publish settings", "error", err)
		return
	}
	var doc *Document
	for name, newTarget := range w.cfg.Targets {
		if ctx.Err() != nil {
			return
		}
		if !enabled(name, settings) {
			continue
		}
		if err := w.sendIfDue(ctx, name, newTarget(settings), &doc); err != nil {
			w.cfg.Log.Error("publish", "target", name, "error", err)
		}
	}
}

// sendIfDue sends to one target if it is behind. doc is built once per round and
// shared, so every target gets the same state. Errors returned here are the
// worker's own; a target's failure is recorded on its row instead.
func (w *Worker) sendIfDue(ctx context.Context, name string, target Target, doc **Document) error {
	row, err := loadTargetRow(ctx, w.cfg.DB, name)
	if err != nil {
		return err
	}
	latest, err := latestOutboxID(ctx, w.cfg.DB)
	if err != nil {
		return err
	}
	now := w.cfg.Now()
	w.mu.Lock()
	resend := w.resendAll[name]
	waiting := w.retries[name]
	w.mu.Unlock()
	behind := latest > row.ackedOutboxID
	switch {
	case !resend && !behind:
		return nil
	case row.stopped && !resend && row.stoppedAtOutboxID >= latest:
		// Nothing new since a failure that retrying cannot fix.
		return nil
	case !waiting.at.IsZero() && now.Before(waiting.at):
		return nil
	}

	changes := everything()
	if !resend && row.ackedOutboxID > 0 {
		if changes, err = changesSince(ctx, w.cfg.DB, row.ackedOutboxID); err != nil {
			return err
		}
	}
	if *doc == nil {
		built, err := Build(ctx, w.cfg.DB)
		if err != nil {
			return err
		}
		*doc = &built
	}

	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	outcome, sendErr := target.Publish(sendCtx, **doc, Attempt{
		Changes: changes, LastRevision: row.lastRevision, Memory: row.memory,
	})
	cancel()
	if sendErr != nil {
		return w.recordFailure(ctx, name, latest, sendErr)
	}
	memory := row.memory
	if outcome.Memory != nil {
		memory = outcome.Memory
	}
	if _, err := w.cfg.DB.ExecContext(ctx, `UPDATE publish_targets SET acked_outbox_id = ?, last_attempt_at = ?,
		last_success_at = ?, last_revision = ?, last_error = '', stopped = 0, memory = ? WHERE name = ?`,
		latest, now.Unix(), now.Unix(), outcome.Revision, string(memory), name); err != nil {
		return err
	}
	w.mu.Lock()
	delete(w.resendAll, name)
	delete(w.retries, name)
	w.mu.Unlock()
	w.cfg.Log.Info("published", "target", name, "revision", outcome.Revision)
	return nil
}

func (w *Worker) recordFailure(ctx context.Context, name string, latest int64, sendErr error) error {
	now := w.cfg.Now()
	stop := IsStop(sendErr)
	w.mu.Lock()
	if stop {
		delete(w.retries, name)
		// The operator's next action decides; a pending resend is used up.
		delete(w.resendAll, name)
	} else {
		delay := w.retries[name].delay * 2
		delay = max(delay, retryDelayMin)
		delay = min(delay, retryDelayMax)
		w.retries[name] = retry{delay: delay, at: now.Add(delay)}
	}
	w.mu.Unlock()
	w.cfg.Log.Warn("publish failed", "target", name, "stopped", stop, "error", sendErr)
	_, err := w.cfg.DB.ExecContext(ctx, `UPDATE publish_targets SET last_attempt_at = ?, last_error = ?, stopped = ?,
		stopped_at_outbox_id = ? WHERE name = ?`, now.Unix(), sendErr.Error(), stop, latest, name)
	return err
}

type targetRow struct {
	ackedOutboxID     int64
	stoppedAtOutboxID int64
	lastAttemptAt     int64
	lastSuccessAt     int64
	lastRevision      int64
	lastError         string
	stopped           bool
	memory            json.RawMessage
}

// loadTargetRow reads a target's row, creating it on first use.
func loadTargetRow(ctx context.Context, db *sql.DB, name string) (targetRow, error) {
	if _, err := db.ExecContext(ctx, `INSERT INTO publish_targets (name) VALUES (?) ON CONFLICT (name) DO NOTHING`, name); err != nil {
		return targetRow{}, err
	}
	var row targetRow
	var memory string
	err := db.QueryRowContext(ctx, `SELECT acked_outbox_id, stopped_at_outbox_id, last_attempt_at, last_success_at,
		last_revision, last_error, stopped, memory FROM publish_targets WHERE name = ?`, name).Scan(
		&row.ackedOutboxID, &row.stoppedAtOutboxID, &row.lastAttemptAt, &row.lastSuccessAt,
		&row.lastRevision, &row.lastError, &row.stopped, &memory)
	row.memory = json.RawMessage(memory)
	return row, err
}

func latestOutboxID(ctx context.Context, q event.Querier) (int64, error) {
	var latest sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT MAX(id) FROM outbox`).Scan(&latest)
	return latest.Int64, err
}

// matchesSince counts the matches whose results changed after acked.
func matchesSince(ctx context.Context, q event.Querier, acked int64) (int, error) {
	var count int
	err := q.QueryRowContext(ctx, `SELECT COUNT(DISTINCT match_key) FROM outbox WHERE id > ? AND match_key <> ''`, acked).Scan(&count)
	return count, err
}

// changesSince merges the sections of every outbox row after acked.
func changesSince(ctx context.Context, q event.Querier, acked int64) (Changes, error) {
	rows, err := q.QueryContext(ctx, `SELECT sections FROM outbox WHERE id > ?`, acked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changes := Changes{}
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		var sections []event.Section
		if err := json.Unmarshal([]byte(text), &sections); err != nil {
			return nil, err
		}
		for _, section := range sections {
			changes[section] = true
		}
	}
	return changes, rows.Err()
}
