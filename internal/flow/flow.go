// Package flow runs an event's matches from load to Post. It connects the arena,
// the live score, stored results and telemetry, and none of them know about each
// other. It works off the control loop, so database time never delays a match.
package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/store"
	"github.com/penguin04172/rallypilot-fms/internal/telemetry"
)

const (
	fieldElementsPeriod      = 50 * time.Millisecond
	fieldElementsBlinkPeriod = 500 * time.Millisecond
	// fieldCounterRunOn covers the scoring grace and the final ball-clearing interval.
	fieldCounterRunOn = 5 * time.Second
	samplePeriod      = 500 * time.Millisecond
	backupsKept       = 50
	backupTimeout     = time.Minute
)

// Stage is where the current match is in its lifecycle.
type Stage string

const (
	StageNone      Stage = "none"      // No match loaded.
	StagePlaying   Stage = "playing"   // Loaded or running; the score is memory only.
	StageReview    Stage = "review"    // Finished; a draft awaits Commit.
	StageCommitted Stage = "committed" // Official; waiting for Post.
	StageFinished  Stage = "finished"  // A test match ended; nothing is stored.
)

// Recorder is the part of telemetry the flow uses. Tests may leave it nil.
type Recorder interface {
	BeginMatch(telemetry.MatchRef)
	RecordStation(telemetry.StationSample)
	RecordScore(telemetry.ScoreSample)
	EndMatch()
	LastPlay(ctx context.Context, key string) (int, error)
}

// Screens is the part of the audience display the flow drives. Tests may leave it nil.
type Screens interface {
	MatchStarted()
	MatchEnded(aborted bool)
	ResultPosted(matchKey string)
	// MatchLoaded follows a match being loaded onto the field.
	MatchLoaded()
	// PlannedBreakStarted begins a planned countdown before the match just loaded.
	PlannedBreakStarted(seconds int, label, nextMatchKey string)
}

// Recording records scheduled matches with OBS. Every call must return at once.
// Tests may leave it nil.
type Recording interface {
	MatchLoaded(key, label string, play int)
	MatchStarted()
	MatchEnded(aborted bool)
	// MatchPosted comes before the next match loads.
	MatchPosted(matchKey string)
	// MatchCleared follows the field being emptied without a posted result.
	MatchCleared()
}

// Queueing tells Nexus what happens on the field. Every call must return at once.
// Tests may leave it nil.
type Queueing interface {
	MatchLoaded(matchKey string)
	MatchStarted(matchKey string)
	// MatchPosted comes before the next match loads.
	MatchPosted(matchKey string)
}

// State describes the current match to clients.
type State struct {
	Stage      Stage          `json:"stage"`
	Match      *event.Match   `json:"match,omitempty"`
	PlayNumber int            `json:"playNumber,omitempty"`
	Live       scoring.Live   `json:"score"`
	Schedule   ScheduleStatus `json:"schedule"`
	// Outcome is who a playoff match under review would go to on its current
	// score and why, so officials see a tiebreak before the result is posted.
	Outcome *Outcome `json:"outcome,omitempty"`
}

// Outcome is a match's winner and, when the score was level, the tiebreak that decided it.
type Outcome struct {
	Winner scoring.Winner `json:"winner"`
	Reason string         `json:"reason,omitempty"`
}

// Config holds a Flow's dependencies.
type Config struct {
	// OnChange, when set, hears which display topic changed: matchLoad or
	// realtimeScore. It runs after the flow lock is released.
	OnChange func(string)
	// OnPosted, when set, hears the key of a result posted for the audience to see.
	OnPosted  func(string)
	Log       *slog.Logger
	DB        *sql.DB
	Arena     *arena.Arena
	Results   *results.Service
	Score     *scoring.Session
	Recorder  Recorder
	Screens   Screens
	Recording Recording
	Queueing  Queueing
	BackupDir string // Empty disables automatic backups.
	// KeepArenaClock runs matches on the arena's default clock rather than the
	// event's, so tests need not wait through a real match. Scoring still reads the
	// event's clock.
	KeepArenaClock bool
}

// Flow coordinates matches.
type Flow struct {
	cfg Config

	mu            sync.Mutex
	stage         Stage
	match         *event.Match
	play          int
	startedAt     time.Time
	ended         bool
	aborted       bool
	stoppedAt     time.Duration
	fieldTimeline season.Timeline
	lastCounters  map[string]int
	lastOutputs   map[string]bool
	running       bool
	autoDone      bool
	draftSaved    bool
	// drawSeed decides a playoff tie nothing scored breaks; see results.DrawSeed.
	drawSeed  int64
	telemetry telemetry.MatchRef
	// scoreAtEnd is the score as the match ended, which the audience already saw.
	// The public view shows it during review, so changes made in review stay
	// private until Post.
	scoreAtEnd scoring.Live

	// The schedule status: the matches around the loaded one, the last start and
	// the cycle it ended.
	previousMatch *neighbourMatch
	nextMatch     *neighbourMatch
	lastStart     time.Time
	lastScheduled int64
	cycle         time.Duration
	cycleDelta    time.Duration
}

// New returns a Flow. Call Recover before serving and Run to process events.
func New(cfg Config) *Flow {
	return &Flow{cfg: cfg, stage: StageNone}
}

// Recover restores a result left pending by a restart, so its review continues.
// A match that was running when the server stopped is simply gone: it has to be
// replayed for fairness.
func (f *Flow) Recover(ctx context.Context) error {
	defer f.notifyLoaded()
	f.mu.Lock()
	defer f.mu.Unlock()
	pending, err := f.cfg.Results.Pending(ctx)
	if err != nil || pending == nil {
		return err
	}
	match, err := event.GetMatch(ctx, f.cfg.DB, pending.MatchKey)
	if err != nil {
		return err
	}
	match.Teams = pending.Teams
	carried, err := f.cfg.Results.CarriedYellows(ctx, match)
	if err != nil {
		return err
	}
	rules, err := results.LoadRules(ctx, f.cfg.DB)
	if err != nil {
		return err
	}
	seed, err := results.DrawSeed(ctx, f.cfg.DB)
	if err != nil {
		return err
	}
	rules.AllianceCards = match.Type == field.MatchPlayoff
	red, blue := split(match.Teams)
	if err := f.cfg.Score.Restore(match.Key, red, blue, pending.Doc, carried, rules, pending.ConfirmedBy); err != nil {
		return err
	}
	f.drawSeed = seed
	f.match = &match
	f.play = pending.PlayNumber
	f.draftSaved = true
	f.stage = StageReview
	if pending.Status != "draft" {
		f.stage = StageCommitted
	}
	f.cfg.Log.Info("restored pending result", "match", match.Key, "play", pending.PlayNumber, "stage", f.stage)
	return nil
}

func split(teams [field.NumStations]int) (red, blue [3]int) {
	copy(red[:], teams[:3])
	copy(blue[:], teams[3:])
	return red, blue
}

// State returns the current match and score.
func (f *Flow) State() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stateLocked()
}

// stateLocked builds State; the caller holds f.mu.
func (f *Flow) stateLocked() State {
	state := State{Stage: f.stage, PlayNumber: f.play, Live: f.cfg.Score.Live(), Schedule: f.scheduleStatusLocked(time.Now())}
	if f.match != nil {
		match := *f.match
		state.Match = &match
		if match.Type == field.MatchPlayoff && (f.stage == StageReview || f.stage == StageCommitted) {
			winner, reason := scoring.DetermineWinner(scoring.MatchTotals{Red: state.Live.Red, Blue: state.Live.Blue},
				results.PlayoffDraw(match.Type, f.drawSeed, match.Key))
			state.Outcome = &Outcome{Winner: winner, Reason: reason}
		}
	}
	return state
}

// PublicState is State for viewers who are not signed in. While a result awaits
// Commit or Post it shows the score as the match ended, not the score under review.
// After a restart that score is gone, so the public then sees no score at all.
func (f *Flow) PublicState() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.stateLocked()
	if state.Stage != StageReview && state.Stage != StageCommitted {
		return state
	}
	state.Live = f.scoreAtEnd
	state.Outcome = nil
	if state.Live.MatchKey == "" && state.Match != nil {
		state.Live = scoring.Live{MatchKey: state.Match.Key}
	}
	return state
}

// Load loads a scheduled match. Replay must be set to run a finished match
// again. Teams, when given, replaces the lineup where the match type allows it.
func (f *Flow) Load(ctx context.Context, key string, replay bool, teams *[field.NumStations]int) error {
	defer f.notifyLoaded()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running {
		return messages.Wrap(event.ErrConflict, "flow.match_running")
	}
	// A match not yet started can give way to another, but a played one waits
	// for its result to be posted or discarded.
	if f.stage == StageReview || f.stage == StageCommitted {
		return messages.Wrap(event.ErrConflict, "flow.post_or_discard_first")
	}
	pending, err := f.cfg.Results.Pending(ctx)
	if err != nil {
		return err
	}
	if pending != nil {
		return messages.Wrap(event.ErrConflict, "flow.result_pending", "match", pending.MatchKey)
	}
	match, err := event.GetMatch(ctx, f.cfg.DB, key)
	if err != nil {
		return err
	}
	if match.Hidden {
		return messages.Wrap(event.ErrConflict, "flow.match_not_needed")
	}
	active, err := event.LevelActive(ctx, f.cfg.DB, match.Type)
	if err != nil {
		return err
	}
	if !active {
		return messages.Wrap(event.ErrConflict, "flow.schedule_inactive")
	}
	if match.Complete() && !replay {
		return messages.Wrap(event.ErrConflict, "flow.replay_explicit")
	}
	if teams != nil {
		if err := f.checkLineup(ctx, match, *teams); err != nil {
			return err
		}
		match.Teams = *teams
	}
	if match.Type == field.MatchPlayoff && (match.RedSeed == 0 || match.BlueSeed == 0) {
		return messages.Wrap(event.ErrConflict, "flow.alliances_unknown")
	}

	play, err := f.nextPlay(ctx, key)
	if err != nil {
		return err
	}
	info := arena.MatchInfo{Type: match.Type, Number: match.Number, Play: play, Teams: match.Teams}
	if err := f.loadOnField(ctx, info); err != nil {
		return err
	}
	previous, next, err := f.findNeighbours(ctx, match)
	if err != nil {
		return err
	}
	if err := f.beginScore(ctx, &match, play); err != nil {
		return err
	}
	f.previousMatch, f.nextMatch = previous, next
	if f.cfg.Screens != nil {
		f.cfg.Screens.MatchLoaded()
	}
	f.recordingLoaded()
	return nil
}

// loadOnField sends a match to the arena with this event's clock and setup.
func (f *Flow) loadOnField(ctx context.Context, info arena.MatchInfo) error {
	settings, err := event.GetSettings(ctx, f.cfg.DB)
	if err != nil {
		return err
	}
	rules, err := results.LoadRules(ctx, f.cfg.DB)
	if err != nil {
		return err
	}
	if !f.cfg.KeepArenaClock {
		info.Timeline = rules.Timeline
	}
	info.NoDriverStations = !settings.UseDriverStations
	return f.cfg.Arena.LoadMatch(ctx, info)
}

func (f *Flow) checkLineup(ctx context.Context, match event.Match, teams [field.NumStations]int) error {
	switch match.Type {
	case field.MatchPractice:
		return nil
	case field.MatchPlayoff:
		alliances, err := event.ListAlliances(ctx, f.cfg.DB)
		if err != nil {
			return err
		}
		for i, team := range teams {
			seed := match.RedSeed
			if i >= 3 {
				seed = match.BlueSeed
			}
			if team == 0 {
				continue
			}
			if seed >= 1 && seed <= len(alliances) && slices.Contains(alliances[seed-1].Members(), team) {
				continue
			}
			for _, other := range alliances {
				if slices.Contains(other.Members(), team) {
					return messages.Wrap(event.ErrInvalid, "flow.team_in_alliance", "team", team, "alliance", other.Seed)
				}
			}
			return messages.Wrap(event.ErrBackupConfirmation, "flow.backup_confirm", "team", team)
		}
		return nil
	}
	return messages.Wrap(event.ErrConflict, "flow.no_team_change")
}

// LoadTest loads an unscheduled test match, whose results are never stored.
func (f *Flow) LoadTest(ctx context.Context, info arena.MatchInfo) error {
	defer f.notifyLoaded()
	if info.Type != field.MatchTest {
		return messages.Wrap(arena.ErrInvalid, "flow.test_only")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running {
		return messages.Wrap(event.ErrConflict, "flow.match_running")
	}
	if f.stage == StageReview || f.stage == StageCommitted {
		return messages.Wrap(event.ErrConflict, "flow.post_or_discard_first")
	}
	pending, err := f.cfg.Results.Pending(ctx)
	if err != nil {
		return err
	}
	if pending != nil {
		return messages.Wrap(event.ErrConflict, "flow.result_pending", "match", pending.MatchKey)
	}
	if err := f.loadOnField(ctx, info); err != nil {
		return err
	}
	if f.cfg.Recording != nil {
		f.cfg.Recording.MatchCleared()
	}
	match := event.Match{
		Key: "test", Type: field.MatchTest, Number: info.Number, Label: "Test", Teams: info.Teams,
	}
	return f.beginScore(ctx, &match, 1)
}

func (f *Flow) beginScore(ctx context.Context, match *event.Match, play int) error {
	carried, err := f.cfg.Results.CarriedYellows(ctx, *match)
	if err != nil {
		return err
	}
	rules, err := results.LoadRules(ctx, f.cfg.DB)
	if err != nil {
		return err
	}
	seed, err := results.DrawSeed(ctx, f.cfg.DB)
	if err != nil {
		return err
	}
	rules.AllianceCards = match.Type == field.MatchPlayoff
	red, blue := split(match.Teams)
	if err := f.cfg.Score.Begin(match.Key, red, blue, carried, rules); err != nil {
		return err
	}
	f.drawSeed = seed
	f.ended = false
	f.aborted = false
	f.stoppedAt = 0
	f.fieldTimeline = rules.Timeline
	outputs := f.cfg.Score.FieldOutputs(season.FieldMoment{Timeline: rules.Timeline})
	f.lastOutputs = maps.Clone(outputs)
	if err := f.cfg.Arena.SetSeasonOutputs(ctx, outputs); err != nil {
		f.cfg.Log.Error("reset season outputs", "error", err)
	}
	f.lastCounters = nil
	f.match = match
	f.play = play
	f.stage = StagePlaying
	f.draftSaved = false
	f.autoDone = false
	f.running = false
	return nil
}

// Reset prepares the same match to run again after an abort or a test match. A
// finished scheduled match must go through Commit or Discard instead.
func (f *Flow) Reset(ctx context.Context) error {
	defer f.notifyLoaded()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running {
		return messages.Wrap(event.ErrConflict, "flow.still_processing")
	}
	if f.stage == StageReview || f.stage == StageCommitted {
		return messages.Wrap(event.ErrConflict, "flow.post_or_discard_first")
	}
	if err := f.cfg.Arena.Reset(ctx); err != nil {
		return err
	}
	if f.match == nil {
		return nil
	}
	if err := f.beginScore(ctx, f.match, f.play); err != nil {
		return err
	}
	// After an abort the match runs again and gets a fresh recording.
	f.recordingLoaded()
	return nil
}

// recordingLoaded tells the recorder and Nexus about the scheduled match on the
// field. Test matches are neither recorded nor queued.
func (f *Flow) recordingLoaded() {
	if f.match == nil || f.match.Type == field.MatchTest {
		return
	}
	if f.cfg.Recording != nil {
		f.cfg.Recording.MatchLoaded(f.match.Key, f.match.Label, f.play)
	}
	if f.cfg.Queueing != nil {
		f.cfg.Queueing.MatchLoaded(f.match.Key)
	}
}

// LineupMatch returns the scheduled match on the field while its lineup can
// still change: loaded and not yet started.
func (f *Flow) LineupMatch() (event.Match, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.match == nil || f.match.Type == field.MatchTest || f.stage != StagePlaying || f.running || f.ended {
		return event.Match{}, false
	}
	return *f.match, true
}

// ReplaceLineup loads the waiting match again with other teams, as a lineup
// change by hand does. It refuses once the match has started or another loaded.
func (f *Flow) ReplaceLineup(ctx context.Context, key string, teams [field.NumStations]int) error {
	current, open := f.LineupMatch()
	if !open || current.Key != key {
		return messages.Wrap(event.ErrConflict, "flow.lineup_closed")
	}
	return f.Load(ctx, key, current.Complete(), &teams)
}

// recordingMatch reports whether the match on the field is recorded.
func (f *Flow) recordingMatch() bool {
	return f.cfg.Recording != nil && f.match != nil && f.match.Type != field.MatchTest
}

// Run processes match milestones and samples telemetry until ctx ends.
func (f *Flow) Run(ctx context.Context) {
	ticker := time.NewTicker(samplePeriod)
	defer ticker.Stop()
	elementsTicker := time.NewTicker(fieldElementsPeriod)
	defer elementsTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-f.cfg.Arena.Events():
			f.handleEvent(ctx, e)
		case <-elementsTicker.C:
			f.driveFieldElements(ctx)
		case <-ticker.C:
			f.sample()
		}
	}
}

func (f *Flow) handleEvent(ctx context.Context, e arena.Event) {
	defer f.notifyScore()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.match == nil {
		return
	}
	switch e.Kind {
	case arena.EventStarted:
		f.startedAt = e.At
		f.running = true
		f.noteCycle(e.At)
		f.telemetry = telemetry.MatchRef{Key: f.match.Key, PlayNumber: f.play}
		if f.match.Type == field.MatchTest {
			f.telemetry.Key = fmt.Sprintf("test-%d", e.At.Unix())
		}
		if f.cfg.Recorder != nil {
			f.cfg.Recorder.BeginMatch(f.telemetry)
		}
		if f.cfg.Screens != nil {
			f.cfg.Screens.MatchStarted()
		}
		if f.recordingMatch() {
			f.cfg.Recording.MatchStarted()
		}
		if f.cfg.Queueing != nil && f.match.Type != field.MatchTest {
			f.cfg.Queueing.MatchStarted(f.match.Key)
		}
	case arena.EventPhase:
		// Teleop starts after the auto scoring grace ends, so the auto count is final.
		if e.PhaseKind == season.PhaseTeleop && !f.autoDone {
			f.autoDone = true
			// Games with nothing to tell robots return no data.
			if data := f.cfg.Score.BeginTeleop(rand.IntN(2) == 0); data != "" {
				if err := f.cfg.Arena.SetGameData(ctx, data); err != nil {
					f.cfg.Log.Error("send game data", "error", err)
				}
			}
		}
	case arena.EventEnded:
		f.ended = true
		f.aborted = e.Aborted
		f.stoppedAt = e.At.Sub(f.startedAt)
		f.running = false
		if f.cfg.Recorder != nil {
			f.cfg.Recorder.EndMatch()
		}
		if f.cfg.Screens != nil {
			f.cfg.Screens.MatchEnded(e.Aborted)
		}
		if f.recordingMatch() {
			f.cfg.Recording.MatchEnded(e.Aborted)
		}
		f.matchEnded(ctx)
	}
}

// nextPlay numbers the coming play after every earlier one, including a play whose
// result was discarded, such as an aborted run: its telemetry is kept under its own
// number, so the replay must not record into it.
func (f *Flow) nextPlay(ctx context.Context, key string) (int, error) {
	play, err := f.cfg.Results.NextPlay(ctx, key)
	if err != nil || f.cfg.Recorder == nil {
		return play, err
	}
	recorded, err := f.cfg.Recorder.LastPlay(ctx, key)
	if err != nil {
		return 0, err
	}
	return max(play, recorded+1), nil
}

// matchEnded opens review. An aborted match is reviewed like any other: the
// scorekeeper either commits the score as it stood or discards it and replays.
func (f *Flow) matchEnded(ctx context.Context) {
	if f.match.Type == field.MatchTest {
		f.stage = StageFinished
		return
	}
	f.stage = StageReview
	// Taken before review begins, so the public score shows no card outcome.
	f.scoreAtEnd = f.cfg.Score.Live()
	f.cfg.Score.BeginReview()
	if err := f.saveDraft(ctx); err != nil {
		f.cfg.Log.Error("save draft result; will retry on the next change", "match", f.match.Key, "error", err)
	}
}

func (f *Flow) saveDraft(ctx context.Context) error {
	doc, err := f.cfg.Score.Document()
	if err != nil {
		return err
	}
	if !f.draftSaved {
		result, err := f.cfg.Results.SaveDraft(ctx, *f.match, doc, f.startedAt.Unix())
		if err != nil {
			return err
		}
		f.draftSaved = true
		f.play = result.PlayNumber
	}
	return f.cfg.Results.UpdateDraft(ctx, doc, f.cfg.Score.ConfirmedBy())
}

func (f *Flow) sample() {
	f.mu.Lock()
	running := f.running
	f.mu.Unlock()
	if !running || f.cfg.Recorder == nil {
		return
	}
	snapshot := f.cfg.Arena.Snapshot()
	for i, station := range snapshot.Stations {
		f.cfg.Recorder.RecordStation(telemetry.StationSample{
			MatchTimeMs: snapshot.MatchTimeMs,
			Station:     field.Station(i),
			Team:        station.Team,
			Link:        station.Link,
			Auto:        snapshot.Phase == "auto",
			Enabled:     station.Enabled,
			EStop:       station.EStop,
			AStop:       station.AStop,
			Bypass:      station.Bypass,
		})
	}
	live := f.cfg.Score.Live()
	f.cfg.Recorder.RecordScore(telemetry.ScoreSample{
		MatchTimeMs: snapshot.MatchTimeMs,
		RedScore:    live.Red.Score,
		BlueScore:   live.Blue.Score,
	})
}

// Core score commands. Any other command belongs to the event's game, which reads
// its own Args.
const (
	CommandAddFoul    = "add_foul"
	CommandUpdateFoul = "update_foul"
	CommandRemoveFoul = "remove_foul"
	CommandSetCard    = "set_card"
)

// ScoreCommand is one change to the live score.
type ScoreCommand struct {
	Command  string           `json:"command"`
	Alliance scoring.Alliance `json:"alliance,omitempty"`
	Major    bool             `json:"major,omitempty"`
	// FoulID names the foul that update_foul and remove_foul act on.
	FoulID int          `json:"foulId,omitempty"`
	Rule   string       `json:"rule,omitempty"`
	Team   int          `json:"team,omitempty"`
	Card   scoring.Card `json:"card,omitempty"`
	// Args are the game's own arguments for a season command.
	Args json.RawMessage `json:"args,omitempty"`
	// Actor is the account sending the command, filled in by the server.
	Actor string `json:"-"`
}

// ApplyScore changes the live score. During review each change is saved at once,
// so review work survives a restart.
func (f *Flow) ApplyScore(ctx context.Context, c ScoreCommand) error {
	defer f.notifyScore()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stage != StagePlaying && f.stage != StageReview && f.stage != StageFinished {
		return messages.Wrap(event.ErrConflict, "flow.score_locked")
	}
	// Nothing scores before the match starts. A card can still be given, since
	// conduct before the match counts toward it.
	if f.stage == StagePlaying && !f.running && c.Command != CommandSetCard {
		return messages.Wrap(event.ErrConflict, "flow.score_before_start")
	}
	if err := f.applyScore(c); err != nil {
		return err
	}
	if f.stage == StageReview {
		return f.saveDraft(ctx)
	}
	return nil
}

func (f *Flow) applyScore(c ScoreCommand) error {
	score := f.cfg.Score
	switch c.Command {
	case CommandAddFoul:
		call := scoring.FoulCall{CalledBy: c.Actor}
		if f.running {
			elapsed := int(time.Since(f.startedAt).Seconds())
			call.MatchSec = &elapsed
		}
		_, err := score.AddCalledFoul(c.Alliance, c.Major, call)
		return err
	case CommandUpdateFoul:
		return score.UpdateFoul(c.FoulID, scoring.FoulChange{Major: c.Major, Team: c.Team, Rule: c.Rule})
	case CommandRemoveFoul:
		return score.RemoveFoul(c.FoulID)
	case CommandSetCard:
		return score.SetCard(c.Team, c.Card)
	}
	return score.ApplySeason(c.Command, c.Alliance, c.Args, time.Since(f.startedAt))
}

// Confirm records the head referee's approval of the reviewed score.
func (f *Flow) Confirm(ctx context.Context, actor string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stage != StageReview {
		return messages.Wrap(event.ErrConflict, "flow.confirm_after_match")
	}
	if err := f.cfg.Score.Confirm(actor); err != nil {
		return err
	}
	return f.saveDraft(ctx)
}

// Unconfirm withdraws the head referee's approval so the reviewed score can
// change again; it has to be confirmed again before it posts.
func (f *Flow) Unconfirm(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stage != StageReview {
		return messages.Wrap(event.ErrConflict, "flow.confirm_after_match")
	}
	if err := f.cfg.Score.Unconfirm(); err != nil {
		return err
	}
	return f.saveDraft(ctx)
}

// ConnectPanel registers a scoring tablet for one alliance until DisconnectPanel.
func (f *Flow) ConnectPanel(alliance scoring.Alliance) (*scoring.Panel, error) {
	// Match control counts the tablets, so it hears of each one coming and going.
	defer f.notifyScore()
	return f.cfg.Score.ConnectPanel(alliance)
}

// DisconnectPanel forgets a scoring tablet, so the match no longer waits for it.
func (f *Flow) DisconnectPanel(panel *scoring.Panel) {
	defer f.notifyScore()
	f.cfg.Score.DisconnectPanel(panel)
}

// PanelSubmitted reports whether a scoring tablet has submitted the current match.
func (f *Flow) PanelSubmitted(panel *scoring.Panel) bool {
	return f.cfg.Score.PanelSubmitted(panel)
}

// SubmitPanel records that a scoring tablet is done with the finished match.
// Scorers submit only after the match, the way the head referee confirms.
func (f *Flow) SubmitPanel(panel *scoring.Panel) error {
	defer f.notifyScore()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stage != StageReview {
		return messages.Wrap(event.ErrConflict, "flow.submit_after_match")
	}
	return f.cfg.Score.SubmitPanel(panel)
}

// Commit makes the reviewed score official. Every connected scoring tablet must
// have submitted and the head referee must have confirmed first.
func (f *Flow) Commit(ctx context.Context, note string) (*results.Result, error) {
	result, _, err := f.commit(ctx, note, false)
	return result, err
}

// CommitAnyway makes the reviewed score official even though a scoring tablet
// has not submitted or the head referee has not confirmed, for when a volunteer
// has already left for their next job. It returns what was missing, for the audit log.
func (f *Flow) CommitAnyway(ctx context.Context, note string) (*results.Result, []string, error) {
	return f.commit(ctx, note, true)
}

// missingSubmissions lists the scoring tablets and head referee confirmation
// still outstanding, in the words the scoring table sees.
func (f *Flow) missingSubmissions() []string {
	var missing []string
	panels := f.cfg.Score.PanelCounts()
	if red := panels.Red; red.Submitted < red.Connected {
		missing = append(missing, messages.New("flow.red_tablets_missing",
			"submitted", red.Submitted, "connected", red.Connected).String())
	}
	if blue := panels.Blue; blue.Submitted < blue.Connected {
		missing = append(missing, messages.New("flow.blue_tablets_missing",
			"submitted", blue.Submitted, "connected", blue.Connected).String())
	}
	if f.cfg.Score.ConfirmedBy() == "" {
		missing = append(missing, messages.New("flow.head_ref_unconfirmed").String())
	}
	return missing
}

func (f *Flow) commit(ctx context.Context, note string, anyway bool) (*results.Result, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stage != StageReview {
		return nil, nil, messages.Wrap(event.ErrConflict, "flow.nothing_to_commit")
	}
	missing := f.missingSubmissions()
	if len(missing) > 0 && !anyway {
		return nil, missing, messages.Wrap(event.ErrConflict, "flow.submissions_missing", "missing", strings.Join(missing, "; "))
	}
	// Writes the latest score first, covering a draft whose earlier save failed.
	if err := f.saveDraft(ctx); err != nil {
		return nil, nil, err
	}
	commit := f.cfg.Results.Commit
	if anyway {
		commit = f.cfg.Results.CommitUnconfirmed
	}
	result, err := commit(ctx, note)
	if err != nil {
		return nil, nil, err
	}
	f.stage = StageCommitted
	f.backup(ctx, result)
	return result, missing, nil
}

// backup copies the database after each official result. It is best effort and
// runs in the background, because a failed backup must not hold up the event.
func (f *Flow) backup(ctx context.Context, result *results.Result) {
	if f.cfg.BackupDir == "" {
		return
	}
	name := fmt.Sprintf("%s-%s-p%d.db", time.Now().Format("20060102-150405"), result.MatchKey, result.PlayNumber)
	// The request behind ctx finishes long before the copy does.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backupTimeout)
	go func() {
		defer cancel()
		if err := store.Backup(ctx, f.cfg.DB, filepath.Join(f.cfg.BackupDir, name)); err != nil {
			f.cfg.Log.Error("automatic backup failed", "error", err)
			return
		}
		if err := store.PruneBackups(f.cfg.BackupDir, backupsKept); err != nil {
			f.cfg.Log.Error("prune backups", "error", err)
		}
	}()
}

// Post publishes the committed result, shows it on the audience display, and
// clears the field for the next match.
func (f *Flow) Post(ctx context.Context) (*results.Result, error) {
	result, err := f.postAndClear(ctx)
	if err != nil {
		return nil, err
	}
	if f.cfg.OnPosted != nil {
		f.cfg.OnPosted(result.MatchKey)
	}
	// The result goes up before the next match loads, so a planned break that
	// starts with it waits for the audience to see the score.
	if f.cfg.Screens != nil {
		f.cfg.Screens.ResultPosted(result.MatchKey)
	}
	f.loadNext(ctx, result.MatchKey)
	return result, nil
}

// PostWithoutDisplay publishes the committed result and leaves the audience
// display as it is.
func (f *Flow) PostWithoutDisplay(ctx context.Context) (*results.Result, error) {
	result, err := f.postAndClear(ctx)
	if err != nil {
		return nil, err
	}
	f.loadNext(ctx, result.MatchKey)
	return result, nil
}

func (f *Flow) postAndClear(ctx context.Context) (*results.Result, error) {
	defer f.notifyLoaded()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stage != StageCommitted {
		return nil, messages.Wrap(event.ErrConflict, "flow.nothing_to_post")
	}
	result, err := f.cfg.Results.Post(ctx)
	if err != nil {
		return nil, err
	}
	f.clear(ctx)
	// The recorder and Nexus hear this before the next match loads.
	if f.cfg.Recording != nil {
		f.cfg.Recording.MatchPosted(result.MatchKey)
	}
	if f.cfg.Queueing != nil {
		f.cfg.Queueing.MatchPosted(result.MatchKey)
	}
	return result, nil
}

// loadNext puts the earliest unplayed match of the same level on the field once
// a result posts, as Cheesy Arena does, so the field network is set up while the
// crew resets. A match skipped earlier, or played out of order, comes back first.
// It stops at the first unplayed match: a playoff match still waiting for its
// alliances is not skipped, and nothing loads once the level is finished. A
// failure only means the operator loads the match by hand, so it is logged.
func (f *Flow) loadNext(ctx context.Context, postedKey string) {
	posted, err := event.GetMatch(ctx, f.cfg.DB, postedKey)
	if err != nil {
		f.cfg.Log.Error("find posted match for next load", "match", postedKey, "error", err)
		return
	}
	level, err := event.ListMatches(ctx, f.cfg.DB, posted.Type)
	if err != nil {
		f.cfg.Log.Error("list matches for next load", "error", err)
		return
	}
	for _, candidate := range level {
		if candidate.Hidden || candidate.Complete() {
			continue
		}
		if candidate.Type == field.MatchPlayoff && (candidate.RedSeed == 0 || candidate.BlueSeed == 0) {
			return
		}
		if err := f.Load(ctx, candidate.Key, false, nil); err != nil {
			f.cfg.Log.Warn("load next match", "match", candidate.Key, "error", err)
			return
		}
		f.startPlannedBreak(ctx, candidate.Key)
		return
	}
}

// startPlannedBreak runs the countdown planned before the match just loaded, as
// Cheesy Arena does with its scheduled breaks.
func (f *Flow) startPlannedBreak(ctx context.Context, matchKey string) {
	if f.cfg.Screens == nil {
		return
	}
	planned, err := event.TakePlannedBreak(ctx, f.cfg.DB, matchKey, time.Now())
	if err != nil {
		f.cfg.Log.Error("find planned break", "match", matchKey, "error", err)
		return
	}
	if planned == nil {
		return
	}
	f.cfg.Screens.PlannedBreakStarted(planned.Seconds, planned.Label, matchKey)
}

// Discard throws away the pending result and loads the same match again, so the
// field is reset and ready for the replay. If the match cannot load, the field
// is left empty for the operator to load by hand.
func (f *Flow) Discard(ctx context.Context) error {
	key, err := f.discardAndClear(ctx)
	if err != nil {
		return err
	}
	if err := f.Load(ctx, key, true, nil); err != nil {
		f.cfg.Log.Warn("load discarded match again", "match", key, "error", err)
	}
	return nil
}

// discardAndClear throws away the pending result, empties the field and returns
// the key of the match it held.
func (f *Flow) discardAndClear(ctx context.Context) (string, error) {
	defer f.notifyLoaded()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stage != StageReview && f.stage != StageCommitted {
		return "", messages.Wrap(event.ErrConflict, "flow.nothing_to_discard")
	}
	if f.draftSaved || f.stage == StageCommitted {
		if _, err := f.cfg.Results.Discard(ctx); err != nil {
			return "", err
		}
	}
	key := f.match.Key
	f.clear(ctx)
	if f.cfg.Recording != nil {
		f.cfg.Recording.MatchCleared()
	}
	return key, nil
}

// clear returns the field and the score to their empty state. A recovered result
// has no running arena match, which is why a refused reset is not an error here.
// WithFieldCleared unloads whatever is on the field, then runs change. It is for
// changes that remove matches from under the field, such as clearing a schedule
// or restoring a backup. It refuses while a match runs or a result awaits review,
// and no match can load until change returns.
func (f *Flow) WithFieldCleared(ctx context.Context, change func(context.Context) error) error {
	defer f.notifyLoaded()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running {
		return messages.Wrap(event.ErrConflict, "flow.match_running")
	}
	if f.stage == StageReview || f.stage == StageCommitted {
		return messages.Wrap(event.ErrConflict, "flow.post_or_discard_first")
	}
	pending, err := f.cfg.Results.Pending(ctx)
	if err != nil {
		return err
	}
	if pending != nil {
		return messages.Wrap(event.ErrConflict, "flow.result_pending", "match", pending.MatchKey)
	}
	f.clear(ctx)
	if f.cfg.Recording != nil {
		f.cfg.Recording.MatchCleared()
	}
	// The schedule status refers to matches that may be about to go.
	f.previousMatch, f.nextMatch = nil, nil
	f.lastStart, f.lastScheduled = time.Time{}, 0
	f.cycle, f.cycleDelta = 0, 0
	return change(ctx)
}

func (f *Flow) clear(ctx context.Context) {
	var blockedErr *arena.BlockedError
	if err := f.cfg.Arena.Reset(ctx); err != nil && !errors.As(err, &blockedErr) {
		f.cfg.Log.Error("reset arena", "error", err)
	}
	if err := f.cfg.Arena.Unload(ctx); err != nil && !errors.As(err, &blockedErr) {
		f.cfg.Log.Error("unload arena", "error", err)
	}
	f.cfg.Score.Close()
	f.scoreAtEnd = scoring.Live{}
	f.ended = false
	f.match = nil
	f.play = 0
	f.draftSaved = false
	f.running = false
	f.stage = StageNone
}

// driveFieldElements runs the season's powered field elements: it turns PLC
// counters into score while the match runs and briefly after, and sends the
// outputs, such as hub motors and lights, when they change.
func (f *Flow) driveFieldElements(ctx context.Context) {
	scoreChanged := false
	defer func() {
		if scoreChanged {
			f.notifyScore()
		}
	}()
	f.mu.Lock()
	defer f.mu.Unlock()
	snapshot := f.cfg.Arena.Snapshot()
	if !snapshot.FieldIO.PLCEnabled {
		return
	}
	elapsed := time.Duration(snapshot.MatchTimeMs) * time.Millisecond
	if f.ended {
		elapsed = time.Since(f.startedAt)
	}
	moment := season.FieldMoment{
		Running: f.running, Ended: f.ended, Aborted: f.aborted, Elapsed: elapsed,
		StoppedAt: f.stoppedAt, Timeline: f.fieldTimeline, FieldEStop: snapshot.FieldEStop,
		BlinkOn: time.Now().UnixMilli()%fieldElementsBlinkPeriod.Milliseconds() < fieldElementsBlinkPeriod.Milliseconds()/2,
	}
	outputs := f.cfg.Score.FieldOutputs(moment)
	stop := f.fieldTimeline.Total()
	if f.aborted {
		stop = f.stoppedAt
	}
	active := f.running || f.ended && elapsed < stop+fieldCounterRunOn
	if active {
		changed := map[string]int{}
		for name, total := range snapshot.FieldIO.Counters {
			if previous, ok := f.lastCounters[name]; !ok || previous != total {
				changed[name] = total
			}
		}
		f.lastCounters = maps.Clone(snapshot.FieldIO.Counters)
		commands := f.cfg.Score.CounterCommands(changed)
		scoreChanged = len(commands) > 0
		for _, command := range commands {
			if err := f.cfg.Score.ApplySeason(command.Command, command.Alliance, command.Args, elapsed); err != nil {
				f.cfg.Log.Error("apply hardware count", "error", err)
			}
		}
		if len(commands) > 0 && f.stage == StageReview {
			if err := f.saveDraft(ctx); err != nil {
				f.cfg.Log.Error("save hardware counts", "error", err)
			}
		}
	}
	if !maps.Equal(outputs, f.lastOutputs) {
		f.lastOutputs = maps.Clone(outputs)
		if err := f.cfg.Arena.SetSeasonOutputs(ctx, outputs); err != nil {
			f.cfg.Log.Error("set season outputs", "error", err)
		}
	}
}

// notifyScore tells displays the live score may have changed. Call it without
// f.mu, since the display reads the score back.
func (f *Flow) notifyScore() {
	if f.cfg.OnChange != nil {
		f.cfg.OnChange("realtimeScore")
	}
}

// notifyLoaded tells displays the match on the field changed, and its score with it.
func (f *Flow) notifyLoaded() {
	if f.cfg.OnChange != nil {
		f.cfg.OnChange("matchLoad")
		f.cfg.OnChange("realtimeScore")
	}
}
