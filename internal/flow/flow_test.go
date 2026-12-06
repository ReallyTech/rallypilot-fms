package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
	"github.com/penguin04172/rallypilot-fms/internal/season/generic"
	"github.com/penguin04172/rallypilot-fms/internal/store"
	"github.com/penguin04172/rallypilot-fms/internal/telemetry"
)

var fastTimeline = season.Timeline{
	{Name: "auto", Kind: season.PhaseAuto, Duration: 30 * time.Millisecond},
	{Name: "pause", Kind: season.PhasePause, Duration: 10 * time.Millisecond},
	{Name: "teleop", Kind: season.PhaseTeleop, Duration: 30 * time.Millisecond},
}

type recordingDS struct {
	mu     sync.Mutex
	frames []field.Frame
}

func (d *recordingDS) Update(frame field.Frame, immediate bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if immediate {
		d.frames = append(d.frames, frame)
	}
}

func (d *recordingDS) sawGameData() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, frame := range d.frames {
		if frame.GameData != "" {
			return frame.GameData
		}
	}
	return ""
}

func (d *recordingDS) lastReplay() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.frames) == 0 {
		return 0
	}
	return d.frames[len(d.frames)-1].ReplayNumber
}

func (*recordingDS) Links() (links [field.NumStations]field.Link) {
	for i := range links {
		links[i] = field.Link{DS: true, Radio: true, Rio: true, Robot: true}
	}
	return links
}

func (*recordingDS) Status() field.ServiceStatus { return field.ServiceStatus{Ready: true} }

type fakeRecorder struct {
	mu       sync.Mutex
	begun    []telemetry.MatchRef
	stations int
	scores   int
	ended    int
}

func (r *fakeRecorder) BeginMatch(m telemetry.MatchRef) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.begun = append(r.begun, m)
}

func (r *fakeRecorder) RecordStation(telemetry.StationSample) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stations++
}

func (r *fakeRecorder) RecordScore(telemetry.ScoreSample) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scores++
}

func (r *fakeRecorder) EndMatch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ended++
}

func (r *fakeRecorder) LastPlay(_ context.Context, key string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	last := 0
	for _, m := range r.begun {
		if m.Key == key {
			last = max(last, m.PlayNumber)
		}
	}
	return last, nil
}

// fakeRecording lists what the flow told the match recorder.
type fakeRecording struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeRecording) note(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeRecording) MatchLoaded(key, label string, play int) {
	f.note(fmt.Sprintf("loaded %s %s %d", key, label, play))
}
func (f *fakeRecording) MatchStarted()               { f.note("started") }
func (f *fakeRecording) MatchEnded(aborted bool)     { f.note(fmt.Sprintf("ended %v", aborted)) }
func (f *fakeRecording) MatchPosted(matchKey string) { f.note("posted " + matchKey) }
func (f *fakeRecording) MatchCleared()               { f.note("cleared") }

func (f *fakeRecording) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

type rig struct {
	t         *testing.T
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	db        *sql.DB
	path      string
	events    *event.Store
	results   *results.Service
	flow      *Flow
	arena     *arena.Arena
	ds        *recordingDS
	recorder  *fakeRecorder
	recording *fakeRecording
	queueing  *fakeQueueing
}

// fakeQueueing lists what the flow told Nexus.
type fakeQueueing struct{ fakeRecording }

func (f *fakeQueueing) MatchLoaded(key string)  { f.note("loaded " + key) }
func (f *fakeQueueing) MatchStarted(key string) { f.note("started " + key) }
func (f *fakeQueueing) MatchPosted(key string)  { f.note("posted " + key) }

func newRig(t *testing.T, path string) *rig {
	return newRigWithPLC(t, path, nil)
}

func newRigWithPLC(t *testing.T, path string, plc arena.FieldIO) *rig {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{
		t: t, ctx: ctx, cancel: cancel, db: db, path: path,
		events: event.NewStore(db), results: results.NewService(db),
		ds: &recordingDS{}, recorder: &fakeRecorder{}, recording: &fakeRecording{}, queueing: &fakeQueueing{},
	}
	log := slog.New(slog.DiscardHandler)
	r.arena = arena.New(log, r.ds, arena.NoNetwork{}, fastTimeline)
	if plc != nil {
		r.arena.AttachField(plc, nil)
	}
	r.flow = New(Config{
		Log: log, DB: db, Arena: r.arena, Results: r.results,
		Score: scoring.NewSession(), Recorder: r.recorder, Recording: r.recording, Queueing: r.queueing, KeepArenaClock: true,
	})
	if err := r.flow.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	r.wg.Go(func() { r.arena.Run(ctx) })
	r.wg.Go(func() { r.flow.Run(ctx) })
	t.Cleanup(r.stop)
	return r
}

func (r *rig) stop() {
	r.cancel()
	r.wg.Wait()
	r.db.Close()
}

func (r *rig) waitFor(what string, condition func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) addTeams(count int) []int {
	r.t.Helper()
	teams := make([]event.Team, count)
	numbers := make([]int, count)
	for i := range teams {
		numbers[i] = 1000 + i
		teams[i] = event.Team{Number: numbers[i], Name: "Team " + strconv.Itoa(numbers[i])}
	}
	r.must(r.events.SaveTeams(r.ctx, teams))
	return numbers
}

// run plays a loaded match to its natural end, applying edits during it.
func (r *rig) run() {
	r.t.Helper()
	r.waitFor("field to be ready", func() bool { return r.arena.Snapshot().CanStart })
	r.must(r.arena.Start(r.ctx))
	r.waitFor("review to open", func() bool { return r.flow.State().Stage == StageReview })
}

// pretendRunning marks the loaded match as under way without starting the
// field, for tests that cannot catch a match this short while it runs, and
// returns the call that undoes it.
func (r *rig) pretendRunning() (undo func()) {
	setRunning := func(running bool) {
		r.flow.mu.Lock()
		defer r.flow.mu.Unlock()
		r.flow.running = running
	}
	setRunning(true)
	return func() { setRunning(false) }
}

// asIfRunning applies score commands as though the match were under way, then
// leaves it waiting to start again.
func (r *rig) asIfRunning(commands ...ScoreCommand) {
	r.t.Helper()
	defer r.pretendRunning()()
	for _, command := range commands {
		r.must(r.flow.ApplyScore(r.ctx, command))
	}
}

func (r *rig) finish() {
	r.t.Helper()
	r.must(r.flow.Confirm(r.ctx, "headref"))
	if _, err := r.flow.Commit(r.ctx, ""); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.flow.Post(r.ctx); err != nil {
		r.t.Fatal(err)
	}
}

// playMatch plays one match where the given alliance outscores the other.
func (r *rig) playMatch(key string, redFuel, blueFuel int) {
	r.t.Helper()
	r.must(r.flow.Load(r.ctx, key, false, nil))
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftEndgame, redFuel)))
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Blue, frc2026.ShiftEndgame, blueFuel)))
	r.finish()
}

// generate makes a schedule and activates it, ready to play.
func (r *rig) generate(request event.ScheduleRequest) ([]event.Match, error) {
	matches, err := r.events.GenerateSchedule(r.ctx, request)
	if err != nil {
		return nil, err
	}
	return matches, r.events.ActivateLevel(r.ctx, request.Type)
}

// adjustFuel is the REBUILT command for a manual fuel correction.
func adjustFuel(alliance scoring.Alliance, shift frc2026.Shift, delta int) ScoreCommand {
	args, err := json.Marshal(map[string]int{"shift": int(shift), "delta": delta})
	if err != nil {
		panic(err)
	}
	return ScoreCommand{Command: "adjust_fuel", Alliance: alliance, Args: args}
}

// withEndgameFuel returns a stored document with its endgame corrections replaced.
func withEndgameFuel(t *testing.T, doc scoring.Document, red, blue int) scoring.Document {
	t.Helper()
	var score frc2026.MatchScore
	if err := json.Unmarshal(doc.Season, &score); err != nil {
		t.Fatal(err)
	}
	score.Red.FuelAdjust[frc2026.ShiftEndgame] = red
	score.Blue.FuelAdjust[frc2026.ShiftEndgame] = blue
	data, err := json.Marshal(&score)
	if err != nil {
		t.Fatal(err)
	}
	doc.Season = data
	return doc
}

func autoFuelPoints(live scoring.Live) any {
	if live.Red.Details == nil {
		return 0
	}
	return live.Red.Details["autoFuelPoints"]
}

func wantConflict(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, event.ErrConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
}

func TestFullEvent(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)

	matches, err := r.generate(event.ScheduleRequest{
		Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 7,
	})
	r.must(err)
	if len(matches) != 4 {
		t.Fatalf("matches = %d", len(matches))
	}

	// Qualification: red always wins by a growing margin.
	for i, match := range matches {
		r.playMatch(match.Key, 20+i, 5)
	}
	rankings, err := r.results.Rankings(r.ctx)
	r.must(err)
	if len(rankings) != 12 {
		t.Fatalf("rankings = %d", len(rankings))
	}
	for i, ranking := range rankings {
		if ranking.Rank != i+1 || ranking.Played != 2 {
			t.Errorf("ranking %d = %+v", i, ranking)
		}
	}
	if rankings[0].RankingPoints < rankings[len(rankings)-1].RankingPoints {
		t.Errorf("rankings out of order: %+v", rankings)
	}
	played, err := r.events.Matches(r.ctx, field.MatchQualification)
	r.must(err)
	for _, match := range played {
		if match.Winner != "red" {
			t.Errorf("%s winner = %q", match.Key, match.Winner)
		}
	}

	// Alliances and a four-alliance double elimination bracket.
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	if _, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil); err != nil {
		t.Fatal(err)
	}

	// Play until the bracket finishes, the lower seed always winning.
	for range 40 {
		state, err := r.results.Playoffs(r.ctx)
		r.must(err)
		if state.Resolution.Complete {
			break
		}
		all, err := r.events.Matches(r.ctx, field.MatchPlayoff)
		r.must(err)
		var next *event.Match
		for i := range all {
			match := &all[i]
			if !match.Hidden && !match.Complete() && match.RedSeed != 0 && match.BlueSeed != 0 {
				next = match
				break
			}
		}
		if next == nil {
			t.Fatalf("bracket stuck: %+v", state.Resolution)
		}
		if next.RedSeed < next.BlueSeed {
			r.playMatch(next.Key, 50, 10)
		} else {
			r.playMatch(next.Key, 10, 50)
		}
	}
	final, err := r.results.Playoffs(r.ctx)
	r.must(err)
	if !final.Resolution.Complete || final.Resolution.ChampionSeed != 1 {
		t.Fatalf("resolution = %+v", final.Resolution)
	}

	// The finished bracket created a Finalist and a Winner award for every team on
	// those alliances, finalists first, and left them private until the upload.
	awards, err := r.events.ListAwards(r.ctx)
	r.must(err)
	finalist := alliances[final.Resolution.FinalistSeed-1].Picks
	wantTeams := append(append([]int{}, finalist...), alliances[0].Picks...)
	if len(awards) != len(wantTeams) {
		t.Fatalf("playoff awards: %+v", awards)
	}
	for i, award := range awards {
		wantKind := event.AwardFinalist
		if i >= len(finalist) {
			wantKind = event.AwardWinner
		}
		if award.Team != wantTeams[i] || award.Kind != wantKind || award.Published {
			t.Errorf("award %d = %+v, want team %d %s", i, award, wantTeams[i], wantKind)
		}
	}
	captions, err := r.events.LowerThirds(r.ctx)
	r.must(err)
	// One introduction per award name, then one caption per team.
	if len(captions) != len(wantTeams)+2 || captions[0].BottomText != "" || captions[0].TopText != "Finalist" {
		t.Errorf("playoff lower thirds: %+v", captions)
	}

	// Results were queued for upload exactly once each, and revisions only grew.
	var queued, distinct int
	r.must(r.db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT revision) FROM outbox`).Scan(&queued, &distinct))
	if queued == 0 || queued != distinct {
		t.Errorf("outbox rows %d, distinct revisions %d", queued, distinct)
	}
}

func TestOnlyActiveSchedulesLoad(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	request := event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1}
	_, err := r.events.GenerateSchedule(r.ctx, request)
	r.must(err)
	wantConflict(t, r.flow.Load(r.ctx, "qm1", false, nil))
	public, err := r.events.PublicMatches(r.ctx, field.MatchQualification)
	r.must(err)
	if len(public) != 0 {
		t.Errorf("inactive schedule is public: %+v", public)
	}

	r.must(r.events.ActivateLevel(r.ctx, field.MatchQualification))
	public, err = r.events.PublicMatches(r.ctx, field.MatchQualification)
	r.must(err)
	if len(public) != 1 {
		t.Errorf("active schedule public matches = %d", len(public))
	}
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.must(r.arena.Unload(r.ctx))

	// Regenerating takes it back: the new schedule has not been announced.
	_, err = r.events.GenerateSchedule(r.ctx, request)
	r.must(err)
	wantConflict(t, r.flow.Load(r.ctx, "qm1", false, nil))
	wantConflict(t, r.events.ActivateLevel(r.ctx, field.MatchPractice))
}

func TestNothingScoresBeforeTheMatchStarts(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	for _, command := range []ScoreCommand{
		adjustFuel(scoring.Red, frc2026.ShiftAuto, 5),
		{Command: CommandAddFoul, Alliance: scoring.Blue},
	} {
		wantConflict(t, r.flow.ApplyScore(r.ctx, command))
	}
	team := r.flow.State().Match.Teams[0]
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandSetCard, Team: team, Card: scoring.CardYellow}))
	live := r.flow.State().Live
	if live.Red.Score != 0 || len(live.FoulList) != 0 {
		t.Errorf("score before start: red %d, fouls %v", live.Red.Score, live.FoulList)
	}
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandAddFoul, Alliance: scoring.Blue}))
}

func TestCommitRequiresConfirmation(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()

	_, err = r.flow.Commit(r.ctx, "")
	wantConflict(t, err)

	r.must(r.flow.Confirm(r.ctx, "headref"))
	if err := r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 1)); !errors.Is(err, scoring.ErrConfirmed) {
		t.Fatalf("edit after confirmation: got %v, want ErrConfirmed", err)
	}
	r.must(r.flow.Unconfirm(r.ctx))
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 1)))
	_, err = r.flow.Commit(r.ctx, "")
	wantConflict(t, err) // Withdrawn, so it needs confirming again.

	r.must(r.flow.Confirm(r.ctx, "headref"))
	_, err = r.flow.Commit(r.ctx, "")
	r.must(err)
}

func TestPublicStateHidesReviewChanges(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	atEnd := r.flow.PublicState().Live.Red.Score

	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftEndgame, 7)))
	if staff := r.flow.State().Live.Red.Score; staff == atEnd {
		t.Fatalf("staff score should follow the review, still %d", staff)
	}
	if public := r.flow.PublicState().Live.Red.Score; public != atEnd {
		t.Errorf("public score moved during review: %d, want %d", public, atEnd)
	}
	r.must(r.flow.Confirm(r.ctx, "headref"))
	_, err = r.flow.Commit(r.ctx, "")
	r.must(err)
	if public := r.flow.PublicState().Live.Red.Score; public != atEnd {
		t.Errorf("public score moved after commit: %d, want %d", public, atEnd)
	}
}

func TestNextMatchBlockedUntilPosted(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)

	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	wantConflict(t, r.flow.Load(r.ctx, "qm2", false, nil))
	wantConflict(t, r.flow.Reset(r.ctx))

	r.must(r.flow.Confirm(r.ctx, "headref"))
	_, err = r.flow.Commit(r.ctx, "")
	r.must(err)
	wantConflict(t, r.flow.Load(r.ctx, "qm2", false, nil))

	// Committed but unposted results must not be publicly readable or uploaded.
	result, err := r.results.Official(r.ctx, "qm1")
	r.must(err)
	if result == nil || result.Posted() {
		t.Fatalf("result = %+v", result)
	}
	var outbox int
	r.must(r.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE match_key = 'qm1'`).Scan(&outbox))
	if outbox != 0 {
		t.Errorf("unposted result reached the outbox")
	}
	if published, err := r.results.Published(r.ctx, "qm1"); err != nil || published != nil {
		t.Fatalf("published before Post: %+v, %v", published, err)
	}
	// Winners and rankings are public, so they must not move before Post either.
	winner := func() string {
		var stored string
		r.must(r.db.QueryRow(`SELECT winner FROM matches WHERE match_key = 'qm1'`).Scan(&stored))
		return stored
	}
	rankedTeams := func() int {
		rankings, err := r.results.Rankings(r.ctx)
		r.must(err)
		played := 0
		for _, ranking := range rankings {
			played += ranking.Played
		}
		return played
	}
	if winner() != "" || rankedTeams() != 0 {
		t.Errorf("commit changed public state: winner %q, played %d", winner(), rankedTeams())
	}

	_, err = r.flow.Post(r.ctx)
	r.must(err)
	if winner() == "" || rankedTeams() == 0 {
		t.Errorf("post did not publish: winner %q, played %d", winner(), rankedTeams())
	}
	r.must(r.flow.Load(r.ctx, "qm2", false, nil))
}

func TestDiscardRemovesResultAndItsConsequences(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)

	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 5)))
	r.must(r.flow.Confirm(r.ctx, "headref"))
	_, err = r.flow.Commit(r.ctx, "")
	r.must(err)
	r.must(r.flow.Discard(r.ctx))

	match, err := event.GetMatch(r.ctx, r.db, "qm1")
	r.must(err)
	if match.Complete() {
		t.Errorf("discarded match still complete: %+v", match)
	}
	rankings, err := r.results.Rankings(r.ctx)
	r.must(err)
	for _, ranking := range rankings {
		if ranking.Played != 0 {
			t.Errorf("discarded result still ranked: %+v", ranking)
		}
	}
	var rows int
	r.must(r.db.QueryRow(`SELECT COUNT(*) FROM match_results`).Scan(&rows))
	if rows != 0 {
		t.Errorf("result rows = %d", rows)
	}
	// The same match is back on the field for the replay. The discarded play keeps
	// its telemetry under its number, so the replay takes the next one.
	if state := r.flow.State(); state.Match == nil || state.Match.Key != "qm1" || state.PlayNumber != 2 ||
		state.Stage != StagePlaying || !state.Live.Open {
		t.Errorf("state after discard = %+v", state)
	}
	r.run()
}

func TestReplayKeepsHistoryAndLatestCounts(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.playMatch("qm1", 30, 10)

	wantConflict(t, r.flow.Load(r.ctx, "qm1", false, nil))
	r.must(r.flow.Load(r.ctx, "qm1", true, nil))
	if state := r.flow.State(); state.PlayNumber != 2 {
		t.Fatalf("play = %d", state.PlayNumber)
	}
	r.run()
	if got := r.ds.lastReplay(); got != 2 {
		t.Errorf("replay number sent to robots = %d", got)
	}
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Blue, frc2026.ShiftEndgame, 99)))
	r.finish()

	match, err := event.GetMatch(r.ctx, r.db, "qm1")
	r.must(err)
	if match.Winner != "blue" {
		t.Errorf("winner = %q, want the replay's result", match.Winner)
	}
	var plays int
	r.must(r.db.QueryRow(`SELECT COUNT(*) FROM match_results WHERE match_key = 'qm1'`).Scan(&plays))
	if plays != 2 {
		t.Errorf("plays kept = %d", plays)
	}
}

// abortMatch starts the loaded match and stops it with the field E-stop's abort.
func (r *rig) abortMatch() {
	r.t.Helper()
	r.waitFor("ready", func() bool { return r.arena.Snapshot().CanStart })
	r.must(r.arena.Start(r.ctx))
	r.must(r.arena.Abort(r.ctx))
	r.waitFor("review to open", func() bool { return r.flow.State().Stage == StageReview })
}

func TestAbortedMatchIsReviewedThenDiscardedForReplay(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.abortMatch()
	if !r.arena.Snapshot().Aborted {
		t.Error("field does not report the abort during review")
	}
	// Officials keep scoring as for any finished match.
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 7)))
	if got := autoFuelPoints(r.flow.State().Live); got != 7 {
		t.Errorf("score during review = %d", got)
	}
	wantConflict(t, r.flow.Reset(r.ctx))

	r.must(r.flow.Discard(r.ctx))
	state := r.flow.State()
	// The aborted run keeps its telemetry under play 1, so the replay is play 2.
	if state.Match == nil || state.Match.Key != "qm1" || state.PlayNumber != 2 || state.Stage != StagePlaying {
		t.Fatalf("state after discard = %+v", state)
	}
	if got := autoFuelPoints(state.Live); got != 0 || r.arena.Snapshot().Aborted {
		t.Errorf("replay starts with fuel %d, aborted %v", got, r.arena.Snapshot().Aborted)
	}
	var rows int
	r.must(r.db.QueryRow(`SELECT COUNT(*) FROM match_results`).Scan(&rows))
	if rows != 0 {
		t.Errorf("discarded abort left %d results", rows)
	}
	r.run()
	r.recorder.mu.Lock()
	begun := slices.Clone(r.recorder.begun)
	r.recorder.mu.Unlock()
	if want := []telemetry.MatchRef{{Key: "qm1", PlayNumber: 1}, {Key: "qm1", PlayNumber: 2}}; !slices.Equal(begun, want) {
		t.Errorf("telemetry recorded %v, want each run under its own play %v", begun, want)
	}
}

func TestAbortedMatchCanBeCommitted(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.abortMatch()
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 7)))
	r.finish()

	match, err := event.GetMatch(r.ctx, r.db, "qm1")
	r.must(err)
	if !match.Complete() {
		t.Errorf("committed abort did not complete the match: %+v", match)
	}
	if state := r.flow.State(); state.Stage != StageNone || r.arena.Snapshot().Aborted {
		t.Errorf("field not reset after posting: stage %s, aborted %v", state.Stage, r.arena.Snapshot().Aborted)
	}
}

func TestRestartDuringReviewKeepsScore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "e.db")
	r := newRig(t, path)
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 42)))
	r.must(r.flow.Confirm(r.ctx, "headref"))
	r.stop()

	restarted := newRig(t, path)
	state := restarted.flow.State()
	if state.Stage != StageReview || state.PlayNumber != 1 || state.Match == nil || state.Match.Key != "qm1" {
		t.Fatalf("state = %+v", state)
	}
	if got := autoFuelPoints(state.Live); got != 42 || !state.Live.Confirmed {
		t.Errorf("restored score: fuel %d confirmed %v", got, state.Live.Confirmed)
	}
	wantConflict(t, restarted.flow.Load(restarted.ctx, "qm1", false, nil))
	if _, err := restarted.flow.Commit(restarted.ctx, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.flow.Post(restarted.ctx); err != nil {
		t.Fatal(err)
	}
	if state := restarted.flow.State(); state.Stage != StageNone {
		t.Errorf("stage after post = %s", state.Stage)
	}
}

func TestRestartDuringMatchMeansReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "e.db")
	r := newRig(t, path)
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.asIfRunning(adjustFuel(scoring.Red, frc2026.ShiftAuto, 42))
	r.stop()

	restarted := newRig(t, path)
	if state := restarted.flow.State(); state.Stage != StageNone || state.Live.Open {
		t.Fatalf("state = %+v", state)
	}
	restarted.must(restarted.flow.Load(restarted.ctx, "qm1", false, nil))
	if got := autoFuelPoints(restarted.flow.State().Live); got != 0 {
		t.Errorf("mid-match score survived a crash: %d", got)
	}
}

func TestGameDataFollowsAutoWinner(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.must(r.flow.LoadTest(r.ctx, arena.MatchInfo{Type: field.MatchTest, Teams: [field.NumStations]int{1, 2, 3, 4, 5, 6}}))
	r.asIfRunning(adjustFuel(scoring.Blue, frc2026.ShiftAuto, 3))
	r.waitFor("ready", func() bool { return r.arena.Snapshot().CanStart })
	r.must(r.arena.Start(r.ctx))
	r.waitFor("test match to finish", func() bool { return r.flow.State().Stage == StageFinished })
	if got := r.ds.sawGameData(); got != "B" {
		t.Errorf("game data = %q", got)
	}
	var rows int
	r.must(r.db.QueryRow(`SELECT COUNT(*) FROM match_results`).Scan(&rows))
	if rows != 0 {
		t.Errorf("test match wrote %d results", rows)
	}
	r.must(r.flow.Reset(r.ctx))
}

func TestTelemetryFollowsMatch(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	r.recorder.mu.Lock()
	defer r.recorder.mu.Unlock()
	if len(r.recorder.begun) != 1 || r.recorder.begun[0] != (telemetry.MatchRef{Key: "qm1", PlayNumber: 1}) {
		t.Errorf("begun = %+v", r.recorder.begun)
	}
	if r.recorder.ended != 1 {
		t.Errorf("ended = %d", r.recorder.ended)
	}
}

func TestRecordingFollowsScheduledMatches(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 1})
	r.must(err)
	r.playMatch("qm1", 3, 1)
	r.waitFor("next match recording", func() bool { return len(r.recording.list()) >= 5 })
	r.must(r.flow.LoadTest(r.ctx, arena.MatchInfo{Type: field.MatchTest, Number: 1}))
	want := []string{
		"loaded qm1 Qualification 1 1", "started", "ended false", "posted qm1",
		"loaded qm2 Qualification 2 1", "cleared",
	}
	if got := r.recording.list(); !slices.Equal(got, want) {
		t.Fatalf("calls %q, want %q", got, want)
	}
	// Nexus hears the same milestones; the test match is not queued.
	wantQueueing := []string{"loaded qm1", "started qm1", "posted qm1", "loaded qm2"}
	if got := r.queueing.list(); !slices.Equal(got, wantQueueing) {
		t.Fatalf("queueing %q, want %q", got, wantQueueing)
	}
}

func TestReplaceLineupOnlyBeforeTheStart(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	teams := r.addTeams(8)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchPractice, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "pm1", false, nil))
	lineup := [field.NumStations]int{teams[7], teams[6], 0, teams[5], teams[4], teams[3]}
	r.must(r.flow.ReplaceLineup(r.ctx, "pm1", lineup))
	if match, open := r.flow.LineupMatch(); !open || match.Teams != lineup {
		t.Fatalf("after replace: %v %v", match.Teams, open)
	}
	wantConflict(t, r.flow.ReplaceLineup(r.ctx, "pm2", lineup))
	r.waitFor("field to be ready", func() bool { return r.arena.Snapshot().CanStart })
	r.must(r.arena.Start(r.ctx))
	r.waitFor("match to run", func() bool { _, open := r.flow.LineupMatch(); return !open })
	wantConflict(t, r.flow.ReplaceLineup(r.ctx, "pm1", lineup))
}

func TestEditResult(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.playMatch("qm1", 30, 10)

	official, err := r.results.Official(r.ctx, "qm1")
	r.must(err)
	doc := withEndgameFuel(t, official.Doc, 30, 50)

	if err := r.results.EditResult(r.ctx, "qm1", doc, "keeper", "  "); !errors.Is(err, event.ErrInvalid) {
		t.Fatalf("blank comment: %v", err)
	}
	r.must(r.results.EditResult(r.ctx, "qm1", doc, "keeper", "miscounted fuel"))

	match, err := event.GetMatch(r.ctx, r.db, "qm1")
	r.must(err)
	if match.Winner != "blue" {
		t.Errorf("winner after edit = %q", match.Winner)
	}
	edits, err := r.results.Edits(r.ctx, "qm1")
	r.must(err)
	if len(edits) != 1 || edits[0].Actor != "keeper" || edits[0].Comment != "miscounted fuel" {
		t.Errorf("edits = %+v", edits)
	}
	rankings, err := r.results.Rankings(r.ctx)
	r.must(err)
	for _, ranking := range rankings {
		if ranking.Team == match.Teams[3] && ranking.Wins != 1 {
			t.Errorf("rankings not recomputed: %+v", ranking)
		}
	}
	var outbox int
	r.must(r.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE match_key = 'qm1'`).Scan(&outbox))
	if outbox != 2 {
		t.Errorf("outbox rows = %d, want the post and the edit", outbox)
	}
}

func TestPlayoffEditCannotChangeAdvancementAfterNextRoundPlayed(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil)
	r.must(err)

	r.playMatch("sf1m1", 50, 10) // 1 beats 4.
	official, err := r.results.Official(r.ctx, "sf1m1")
	r.must(err)

	// Before the next round is played, the correction is allowed to change the winner.
	flipped := withEndgameFuel(t, official.Doc, 0, 60)
	r.must(r.results.EditResult(r.ctx, "sf1m1", flipped, "keeper", "wrong count"))
	match, err := event.GetMatch(r.ctx, r.db, "sf3m1")
	r.must(err)
	if match.RedSeed != 4 {
		t.Fatalf("next match seed = %d, want 4 after correction", match.RedSeed)
	}

	// Play on, then the same correction must be refused.
	r.playMatch("sf2m1", 50, 10)
	r.playMatch("sf3m1", 50, 10)
	if err := r.results.EditResult(r.ctx, "sf1m1", official.Doc, "keeper", "changed mind"); !errors.Is(err, event.ErrConflict) {
		t.Fatalf("edit after next round: %v", err)
	}

	// A correction that keeps the same winner stays allowed.
	same := withEndgameFuel(t, flipped, 0, 70)
	r.must(r.results.EditResult(r.ctx, "sf1m1", same, "keeper", "exact count"))
}

func TestPlayoffRedCardLosesMatch(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil)
	r.must(err)

	r.must(r.flow.Load(r.ctx, "sf1m1", false, nil))
	// A card given before the match ends must not touch the score yet.
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1000, Card: scoring.CardRed}))
	if r.flow.State().Live.Red.Disqualified {
		t.Error("card disqualified the alliance before the match ended")
	}
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 99)))
	if r.flow.PublicState().Live.Red.Disqualified {
		t.Error("public score shows the disqualification before posting")
	}

	// Officials see the loss while reviewing, before anything is posted.
	state := r.flow.State()
	if !state.Live.Red.Disqualified || state.Live.Red.Score != 0 || state.Outcome == nil || state.Outcome.Winner != "blue" {
		t.Errorf("under review: red %+v, outcome %+v", state.Live.Red, state.Outcome)
	}
	r.finish()

	match, err := event.GetMatch(r.ctx, r.db, "sf1m1")
	r.must(err)
	if match.Winner != "blue" {
		t.Errorf("winner = %q", match.Winner)
	}
}

func TestPlayoffYellowCarriesForTheWholeAlliance(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil)
	r.must(err)

	// Seed 1 plays red, wins, and 1000 takes a yellow card.
	r.must(r.flow.Load(r.ctx, "sf1m1", false, nil))
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 99)))
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1000, Card: scoring.CardYellow}))
	r.finish()

	result, err := r.results.Official(r.ctx, "sf1m1")
	r.must(err)
	for _, team := range []string{"1000", "1001", "1002"} {
		if result.Doc.Cards[team] != scoring.CardYellow {
			t.Errorf("stored card of %s = %q, want yellow", team, result.Doc.Cards[team])
		}
	}

	// Every match up to seed 1's next one; the others play out without cards.
	next := ""
	for played := true; next == "" && played; {
		matches, err := event.ListMatches(r.ctx, r.db, field.MatchPlayoff)
		r.must(err)
		played = false
		for _, match := range matches {
			if match.Complete() || match.RedSeed == 0 || match.BlueSeed == 0 {
				continue
			}
			if match.RedSeed == 1 || match.BlueSeed == 1 {
				next = match.Key
			} else {
				r.playMatch(match.Key, 50, 10)
				played = true
			}
			break
		}
	}
	if next == "" {
		t.Fatal("seed 1 has no next match")
	}
	r.must(r.flow.Load(r.ctx, next, false, nil))
	if got := r.flow.State().Live.Carried; !slices.Equal(got, []int{1000, 1001, 1002}) {
		t.Errorf("carried = %v, want the whole alliance", got)
	}
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1001, Card: scoring.CardYellow}))
	for _, team := range []string{"1000", "1001", "1002"} {
		if got := r.flow.State().Live.Cards[team]; got != scoring.CardRed {
			t.Errorf("card of %s = %q, want the alliance's red", team, got)
		}
	}
	if got := len(r.flow.State().Live.Cards); got != 3 {
		t.Errorf("%d teams hold cards, want only the alliance's 3", got)
	}
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1002, Card: scoring.CardNone}))
	if got := r.flow.State().Live.Cards; len(got) != 0 {
		t.Errorf("cards left after clearing one team = %v", got)
	}
}

func TestPlayoffLineup(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(16)
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 4*i, 1001 + 4*i, 1002 + 4*i, 1003 + 4*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil)
	r.must(err)

	// Seed 1 v seed 4. The fourth pick may play; another alliance's team may not.
	good := [field.NumStations]int{1003, 1001, 1002, 1012, 1013, 1014}
	r.must(r.flow.Load(r.ctx, "sf1m1", false, &good))
	if got := r.flow.State().Match.Teams; got != good {
		t.Errorf("teams = %v", got)
	}

	// A member of another alliance is refused outright.
	bad := [field.NumStations]int{1004, 1001, 1002, 1012, 1013, 1014}
	if err := r.flow.Load(r.ctx, "sf1m1", false, &bad); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("member of another alliance in lineup: %v", err)
	}
}

func TestBackupTeamJoinsTheAlliance(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(13)
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil)
	r.must(err)

	// Team 1012 is on no alliance. Seed 1 v seed 4; 1012 replaces 1002.
	withBackup := [field.NumStations]int{1000, 1001, 1012, 1009, 1010, 1011}
	if err := r.flow.Load(r.ctx, "sf1m1", false, &withBackup); !errors.Is(err, event.ErrBackupConfirmation) {
		t.Fatalf("unconfirmed backup: %v", err)
	}
	r.must(r.results.AddBackups(r.ctx, "sf1m1", withBackup))
	r.must(r.flow.Load(r.ctx, "sf1m1", false, &withBackup))
	saved, err := r.events.Alliances(r.ctx)
	r.must(err)
	if len(saved[0].Backups) != 1 || saved[0].Backups[0] != 1012 {
		t.Fatalf("alliance 1 = %+v", saved[0])
	}
	if !errors.Is(r.results.RemoveBackup(r.ctx, 2, 1012), event.ErrNotFound) {
		t.Error("removed a backup from the wrong alliance")
	}

	// Not on the field yet, so it could still be taken back; play the match.
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftEndgame, 50)))
	r.finish()
	wantConflict(t, r.results.RemoveBackup(r.ctx, 1, 1012))

	// The alliance's next match defaults to the lineup it last played.
	r.playMatch("sf2m1", 50, 10)
	next, err := event.GetMatch(r.ctx, r.db, "sf3m1")
	r.must(err)
	if next.RedSeed != 1 || next.Teams[2] != 1012 {
		t.Errorf("next match = seed %d, lineup %v", next.RedSeed, next.Teams)
	}
	played, err := event.GetMatch(r.ctx, r.db, "sf1m1")
	r.must(err)
	if played.Teams != withBackup {
		t.Errorf("played match teams = %v", played.Teams)
	}

	// The replaced team can come back, since it is still a member.
	returning := [field.NumStations]int{1000, 1001, 1002, next.Teams[3], next.Teams[4], next.Teams[5]}
	r.must(r.flow.Load(r.ctx, "sf3m1", false, &returning))
}

func TestBackupLimit(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(16)
	alliances := make([]event.Alliance, 2)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatSingle, nil)
	r.must(err)

	first := [field.NumStations]int{1006, 1001, 1002, 1003, 1004, 1005}
	r.must(r.results.AddBackups(r.ctx, "f1m1", first))
	second := [field.NumStations]int{1007, 1001, 1002, 1003, 1004, 1005}
	wantConflict(t, r.results.AddBackups(r.ctx, "f1m1", second))
	if err := r.results.AddBackups(r.ctx, "f1m1", [field.NumStations]int{9999, 1001, 1002, 1003, 1004, 1005}); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("unknown team: %v", err)
	}

	// An event can allow more, and a backup that has not played can be taken back.
	settings, err := r.events.Settings(r.ctx)
	r.must(err)
	settings.BackupLimit = 2
	r.must(r.events.SaveSettings(r.ctx, settings))
	r.must(r.results.AddBackups(r.ctx, "f1m1", second))
	r.must(r.results.RemoveBackup(r.ctx, 1, 1006))
	saved, err := r.events.Alliances(r.ctx)
	r.must(err)
	if len(saved[0].Backups) != 1 || saved[0].Backups[0] != 1007 {
		t.Errorf("backups = %v", saved[0].Backups)
	}
	if err := r.results.AddBackups(r.ctx, "nope", first); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("unknown match: %v", err)
	}
}

func TestHiddenAndUndecidedMatchesCannotLoad(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil)
	r.must(err)

	wantConflict(t, r.flow.Load(r.ctx, "sf3m1", false, nil)) // Sources not yet played.
	wantConflict(t, r.flow.Load(r.ctx, "f1m3", false, nil))  // A spare final match.
}

func TestAlliancesLockOnceStarted(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	alliances := make([]event.Alliance, 2)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	if err := r.results.SaveAlliances(r.ctx, []event.Alliance{{Seed: 2, Picks: []int{1000}}}); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("gap in seeds: %v", err)
	}
	if err := r.results.SaveAlliances(r.ctx, []event.Alliance{{Seed: 1, Picks: []int{1000}}, {Seed: 2, Picks: []int{1000}}}); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("team in two alliances: %v", err)
	}
	if err := r.results.SaveAlliances(r.ctx, []event.Alliance{{Seed: 1, Picks: []int{9999}}}); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("unknown team: %v", err)
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatSingle, nil)
	r.must(err)
	r.playMatch("f1m1", 50, 10)

	wantConflict(t, r.results.SaveAlliances(r.ctx, alliances))
	_, err = r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, nil)
	wantConflict(t, err)
}

func TestScheduleLockedOnceResultsExist(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	request := event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1}
	_, err := r.generate(request)
	r.must(err)
	_, err = r.generate(request)
	r.must(err) // Regenerating before play is fine.

	r.playMatch("qm1", 10, 5)
	_, err = r.generate(request)
	wantConflict(t, err)
	wantConflict(t, r.events.DeleteTeam(r.ctx, 1000))
}

func TestCarriedYellowBecomesRed(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 1})
	r.must(err)

	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1000, Card: scoring.CardYellow}))
	r.finish()

	r.must(r.flow.Load(r.ctx, "qm2", false, nil))
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1000, Card: scoring.CardYellow}))
	if got := r.flow.State().Live.Cards["1000"]; got != scoring.CardRed {
		t.Errorf("second yellow = %q", got)
	}
	r.finish()

	rankings, err := r.results.Rankings(r.ctx)
	r.must(err)
	for _, ranking := range rankings {
		if ranking.Team == 1000 && ranking.Disqualifications != 1 {
			t.Errorf("red card should disqualify in qualification: %+v", ranking)
		}
	}
}

func TestAutomaticBackupOutlivesItsRequest(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	dir := filepath.Join(t.TempDir(), "backups")
	r.flow.cfg.BackupDir = dir
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	r.must(r.flow.Confirm(r.ctx, "headref"))

	// An HTTP handler's context ends as soon as it returns.
	request, finish := context.WithCancel(r.ctx)
	if _, err := r.flow.Commit(request, ""); err != nil {
		t.Fatal(err)
	}
	finish()

	// Only a finished backup has the .db name.
	var finished []string
	r.waitFor("backup file", func() bool {
		finished, _ = filepath.Glob(filepath.Join(dir, "*.db"))
		return len(finished) == 1
	})
	copied, err := store.Open(r.ctx, finished[0])
	r.must(err)
	defer copied.Close()
	var committed int
	r.must(copied.QueryRow(`SELECT COUNT(*) FROM match_results WHERE status = 'committed'`).Scan(&committed))
	if committed != 1 {
		t.Errorf("backup holds %d committed results", committed)
	}
}

func TestResetRefusedUntilEndIsProcessed(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.flow.mu.Lock()
	r.flow.running = true
	r.flow.mu.Unlock()
	wantConflict(t, r.flow.Reset(r.ctx))
	wantConflict(t, r.flow.Load(r.ctx, "qm1", false, nil))
	wantConflict(t, r.flow.LoadTest(r.ctx, arena.MatchInfo{Type: field.MatchTest}))
	r.flow.mu.Lock()
	r.flow.running = false
	r.flow.mu.Unlock()
}

func TestReplayDoesNotCarryItsOwnYellow(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1000, Card: scoring.CardYellow}))
	r.finish()

	r.must(r.flow.Load(r.ctx, "qm1", true, nil))
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: "set_card", Team: 1000, Card: scoring.CardYellow}))
	if got := r.flow.State().Live.Cards["1000"]; got != scoring.CardYellow {
		t.Errorf("replay yellow = %q", got)
	}
}

// setTotal is the generic game's only command.
func setTotal(alliance scoring.Alliance, total int) ScoreCommand {
	return ScoreCommand{Command: "set_total", Alliance: alliance, Args: json.RawMessage(`{"total":` + strconv.Itoa(total) + `}`)}
}

// useGeneric switches the event to a total-only game with two robots a side.
func (r *rig) useGeneric() {
	r.t.Helper()
	settings, err := r.events.SelectSeason(r.ctx, generic.ID)
	r.must(err)
	settings.TeamsPerAlliance = 2
	settings.UseDriverStations = false
	r.must(r.events.SaveSettings(r.ctx, settings))
}

func TestGenericGameWithoutDriverStations(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.useGeneric()
	r.addTeams(8)
	matches, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 3})
	r.must(err)
	if len(matches) != 4 {
		t.Fatalf("matches = %d, want 4 at two teams a side", len(matches))
	}
	if matches[0].Teams[2] != 0 || matches[0].Teams[5] != 0 {
		t.Fatalf("third stations should be empty: %v", matches[0].Teams)
	}

	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	snapshot := r.arena.Snapshot()
	if !snapshot.NoDriverStations {
		t.Fatal("snapshot should say the match runs without Driver Stations")
	}
	for _, station := range snapshot.Stations {
		if !station.Bypass {
			t.Errorf("%s not bypassed", station.Station)
		}
	}
	r.waitFor("field to be ready", func() bool { return r.arena.Snapshot().CanStart })
	r.must(r.arena.Start(r.ctx))
	r.waitFor("review to open", func() bool { return r.flow.State().Stage == StageReview })

	// A total plus the opponent's fouls makes the score.
	r.must(r.flow.ApplyScore(r.ctx, setTotal(scoring.Red, 30)))
	r.must(r.flow.ApplyScore(r.ctx, setTotal(scoring.Blue, 28)))
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandAddFoul, Alliance: scoring.Red}))
	live := r.flow.State().Live
	if live.Red.Score != 30 || live.Blue.Score != 33 || live.Blue.FoulPoints != 5 {
		t.Errorf("live = red %+v blue %+v", live.Red, live.Blue)
	}
	r.finish()

	match, err := event.GetMatch(r.ctx, r.db, "qm1")
	r.must(err)
	if match.Winner != "blue" {
		t.Errorf("winner = %q", match.Winner)
	}
	rankings, err := r.results.Rankings(r.ctx)
	r.must(err)
	if rankings[0].RankingPoints != 3 || rankings[0].Averages["average_match_points"] != 28 {
		t.Errorf("top ranking = %+v", rankings[0])
	}
}

func TestPlayoffTieGoesToTheDraw(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.useGeneric()
	r.addTeams(8)
	alliances := []event.Alliance{{Seed: 1, Picks: []int{1000, 1001}}, {Seed: 2, Picks: []int{1002, 1003}}}
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	_, err := r.results.GeneratePlayoffs(r.ctx, playoff.FormatSingle, nil)
	r.must(err)

	r.must(r.flow.Load(r.ctx, "f1m1", false, nil))
	if got := r.flow.State().Match.Teams; got != ([field.NumStations]int{1000, 1001, 0, 1002, 1003, 0}) {
		t.Fatalf("lineup = %v", got)
	}
	r.run()
	r.must(r.flow.ApplyScore(r.ctx, setTotal(scoring.Red, 20)))
	r.must(r.flow.ApplyScore(r.ctx, setTotal(scoring.Blue, 20)))
	// Officials see who the level score goes to, and why, before anything posts.
	preview := r.flow.State().Outcome
	if preview == nil || preview.Reason != scoring.ReasonRandomDraw || preview.Winner == scoring.WinnerTie {
		t.Fatalf("review outcome = %+v", preview)
	}
	if public := r.flow.PublicState().Outcome; public != nil {
		t.Errorf("public state shows the outcome under review: %+v", public)
	}
	r.finish()

	match, err := event.GetMatch(r.ctx, r.db, "f1m1")
	r.must(err)
	if match.Winner != string(preview.Winner) || match.TiebreakCause != scoring.ReasonRandomDraw {
		t.Fatalf("posted %q (%s), review said %q", match.Winner, match.TiebreakCause, preview.Winner)
	}
	state, err := r.results.Playoffs(r.ctx)
	r.must(err)
	final := state.Resolution.Contests[0]
	if final.Played != 1 || final.RedWins+final.BlueWins != 1 {
		t.Errorf("the drawn tie did not count as a win: %+v", final)
	}
}

func TestEventClockAndScoringSettings(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	settings, err := r.events.Settings(r.ctx)
	r.must(err)
	if settings.SeasonID != frc2026.ID || settings.TeamsPerAlliance != 3 || !settings.UseDriverStations {
		t.Fatalf("defaults = %+v", settings)
	}

	// A season refuses a clock it cannot be scored on.
	bad := settings
	bad.PhaseSeconds = map[string]int{"shift_2": 30}
	if err := r.events.SaveSettings(r.ctx, bad); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("uneven shifts: %v", err)
	}
	bad.PhaseSeconds = map[string]int{"auto": 0}
	if err := r.events.SaveSettings(r.ctx, bad); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("no auto: %v", err)
	}
	longer := settings
	longer.PhaseSeconds = map[string]int{"auto": 15, "pause": 0}
	r.must(r.events.SaveSettings(r.ctx, longer))
	rules, err := results.LoadRules(r.ctx, r.db)
	r.must(err)
	if got := rules.Timeline.Total(); got != 155*time.Second {
		t.Errorf("clock = %v", got)
	}
	if rules.Timeline[1].Name != "transition_shift" {
		t.Errorf("a zero phase should be removed: %+v", rules.Timeline)
	}

	// The team count locks with a schedule, scoring and the season with a result.
	r.addTeams(6)
	_, err = r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	fewer := longer
	fewer.TeamsPerAlliance = 2
	wantConflict(t, r.events.SaveSettings(r.ctx, fewer))

	r.playMatch("qm1", 10, 5)
	costlier := longer
	costlier.MajorFoulPoints = 99
	wantConflict(t, r.events.SaveSettings(r.ctx, costlier))
	_, err = r.events.SelectSeason(r.ctx, generic.ID)
	wantConflict(t, err)
	// Phase lengths only affect later matches, so they stay open.
	shorter := longer
	shorter.PhaseSeconds = map[string]int{"auto": 10}
	r.must(r.events.SaveSettings(r.ctx, shorter))
}

func TestRuleModule(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.must(r.flow.LoadTest(r.ctx, arena.MatchInfo{Type: field.MatchTest, Teams: [field.NumStations]int{1, 2, 3, 4, 5, 6}}))
	stopPretending := r.pretendRunning()
	nextID := 0
	// call adds a foul for team 1 and names its rule, the way a referee fills in a row.
	call := func(rule string, major bool) {
		t.Helper()
		nextID++
		r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandAddFoul, Alliance: scoring.Red, Major: major}))
		r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandUpdateFoul, FoulID: nextID, Team: 1, Rule: rule, Major: major}))
	}
	r.must(r.flow.ApplyScore(r.ctx, adjustFuel(scoring.Red, frc2026.ShiftAuto, 100)))
	call("G401", false)
	call("G402", true)
	live := r.flow.State().Live
	if live.Fouls.Red != (scoring.AllianceFouls{Minor: 1, Major: 1}) || live.Blue.FoulPoints != 20 || live.Red.BonusRP != 1 {
		t.Fatalf("after calls: fouls %+v blue %+v red %+v", live.Fouls.Red, live.Blue, live.Red)
	}

	// G206 gives no foul credit and costs the bonus ranking points.
	call("G206", false)
	live = r.flow.State().Live
	if live.Fouls.Red.Minor != 1 || live.Red.BonusRP != 0 || !live.Red.NoBonusRP {
		t.Fatalf("after G206: %+v %+v", live.Fouls.Red, live.Red)
	}
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandRemoveFoul, FoulID: 3}))
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandRemoveFoul, FoulID: 1}))
	live = r.flow.State().Live
	if live.Fouls.Red != (scoring.AllianceFouls{Major: 1}) || live.Red.BonusRP != 1 || len(live.FoulList) != 1 {
		t.Fatalf("after removal: %+v %+v", live.Fouls.Red, live.Red)
	}
	for range 2 {
		r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandAddFoul, Alliance: scoring.Blue, Major: true}))
	}
	if got := r.flow.State().Live.Red.OpponentMajorFoulPoints; got != 30 {
		t.Errorf("opponent major points = %d", got)
	}
	if err := r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandRemoveFoul, FoulID: 99}); !errors.Is(err, scoring.ErrInvalid) {
		t.Errorf("removing a missing foul: %v", err)
	}

	// Without the module the rule commands are refused and counting still works.
	settings, err := r.events.Settings(r.ctx)
	r.must(err)
	settings.UseRuleModule = false
	r.must(r.events.SaveSettings(r.ctx, settings))
	stopPretending()
	r.must(r.flow.LoadTest(r.ctx, arena.MatchInfo{Type: field.MatchTest, Teams: [field.NumStations]int{1, 2, 3, 4, 5, 6}}))
	r.pretendRunning()
	r.must(r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandAddFoul, Alliance: scoring.Red}))
	if err := r.flow.ApplyScore(r.ctx, ScoreCommand{Command: CommandUpdateFoul, FoulID: 1, Rule: "G401"}); !errors.Is(err, scoring.ErrInvalid) {
		t.Errorf("rule without module: %v", err)
	}
	if live := r.flow.State().Live; live.Fouls.Red.Minor != 1 {
		t.Errorf("fouls without module = %+v", live.Fouls.Red)
	}
}

func TestPendingResultCannotBeEditedAround(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	r.playMatch("qm1", 30, 10)
	official, err := r.results.Official(r.ctx, "qm1")
	r.must(err)

	r.must(r.flow.Load(r.ctx, "qm1", true, nil))
	r.run()
	wantConflict(t, r.results.EditResult(r.ctx, "qm1", official.Doc, "keeper", "during review"))
	r.finish()
	r.must(r.results.EditResult(r.ctx, "qm1", official.Doc, "keeper", "after post"))
}

type hubPLC struct {
	mu    sync.Mutex
	count int
	motor bool
}

func (plc *hubPLC) Inputs() field.PLCInputs {
	plc.mu.Lock()
	defer plc.mu.Unlock()
	return field.PLCInputs{Healthy: true, Counters: map[string]int{"red_hub_count": plc.count}}
}
func (plc *hubPLC) SetOutputs(outputs field.PLCOutputs) {
	plc.mu.Lock()
	defer plc.mu.Unlock()
	plc.motor = outputs.Season["red_hub_motor"]
}
func TestHardwareHubScoring(t *testing.T) {
	plc := &hubPLC{}
	rig := newRigWithPLC(t, filepath.Join(t.TempDir(), "hubs.db"), plc)
	rig.must(rig.arena.SetFieldSetup(rig.ctx, arena.FieldSetup{PLCEnabled: true}))
	rig.must(rig.flow.LoadTest(rig.ctx, arena.MatchInfo{Type: field.MatchTest, Timeline: season.Timeline{
		{Name: "auto", Kind: season.PhaseAuto, Duration: 500 * time.Millisecond},
	}}))
	rig.waitFor("ready", func() bool { return rig.arena.Snapshot().CanStart })
	rig.must(rig.arena.Start(rig.ctx))
	rig.waitFor("motor on", func() bool { plc.mu.Lock(); defer plc.mu.Unlock(); return plc.motor })
	rig.must(rig.flow.cfg.Score.Confirm("headref"))
	plc.mu.Lock()
	plc.count = 5
	plc.mu.Unlock()
	rig.waitFor("fuel", func() bool { return rig.flow.cfg.Score.Live().Red.Score == 5 })
	if rig.flow.cfg.Score.ConfirmedBy() != "headref" {
		t.Fatal("hardware count cleared confirmation")
	}
	rig.waitFor("match end", func() bool { return rig.flow.State().Stage == StageFinished })
	rig.flow.mu.Lock()
	rig.flow.startedAt = time.Now().Add(-rig.flow.fieldTimeline.Total() - 10*time.Second)
	rig.flow.mu.Unlock()
	rig.waitFor("motor off", func() bool { plc.mu.Lock(); defer plc.mu.Unlock(); return !plc.motor })
}

func TestPostLoadsTheNextMatch(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	matches, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 1})
	r.must(err)
	if len(matches) != 2 {
		t.Fatalf("matches = %d, want 2", len(matches))
	}

	r.playMatch(matches[0].Key, 5, 0)
	state := r.flow.State()
	if state.Match == nil || state.Match.Key != matches[1].Key || state.Stage != StagePlaying {
		t.Fatalf("after posting %s the field has %+v at stage %s, want %s loaded", matches[0].Key, state.Match, state.Stage, matches[1].Key)
	}

	r.playMatch(matches[1].Key, 0, 5)
	if state := r.flow.State(); state.Match != nil || state.Stage != StageNone {
		t.Fatalf("after the last match the field has %+v at stage %s, want nothing loaded", state.Match, state.Stage)
	}
}

func TestPostLoadsTheEarliestUnplayedMatch(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	matches, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 3, Seed: 1})
	r.must(err)
	if len(matches) < 3 {
		t.Fatalf("matches = %d, want at least 3", len(matches))
	}

	// The crew plays the second match first; the skipped first one comes back next.
	r.playMatch(matches[1].Key, 5, 0)
	if state := r.flow.State(); state.Match == nil || state.Match.Key != matches[0].Key {
		t.Fatalf("after posting %s the field has %+v, want %s", matches[1].Key, state.Match, matches[0].Key)
	}
	r.playMatch(matches[0].Key, 5, 0)
	if state := r.flow.State(); state.Match == nil || state.Match.Key != matches[2].Key {
		t.Fatalf("after posting %s the field has %+v, want %s", matches[0].Key, state.Match, matches[2].Key)
	}
}

func TestAnotherMatchLoadsUntilTheStart(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)

	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	// Loaded by mistake: the right match takes its place before the start.
	r.must(r.flow.Load(r.ctx, "qm2", false, nil))
	if state := r.flow.State(); state.Match == nil || state.Match.Key != "qm2" || state.Stage != StagePlaying {
		t.Fatalf("field has %+v at stage %s, want qm2 waiting to start", state.Match, state.Stage)
	}
	// A played match waits for its result first.
	r.run()
	wantConflict(t, r.flow.Load(r.ctx, "qm1", false, nil))
	wantConflict(t, r.flow.LoadTest(r.ctx, arena.MatchInfo{Type: field.MatchTest}))
}

func TestCommitWaitsForEveryScoringPanel(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	panel, err := r.flow.ConnectPanel(scoring.Red)
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	if err := r.flow.SubmitPanel(panel); !errors.Is(err, event.ErrConflict) {
		t.Errorf("submit before the match ended: %v", err)
	}
	r.run()
	r.must(r.flow.Confirm(r.ctx, "headref"))
	if _, err := r.flow.Commit(r.ctx, ""); !errors.Is(err, event.ErrConflict) {
		t.Fatalf("commit with a red tablet still scoring: %v", err)
	}
	r.must(r.flow.SubmitPanel(panel))
	if !r.flow.PanelSubmitted(panel) {
		t.Fatal("submission not recorded")
	}
	if _, err := r.flow.Commit(r.ctx, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.flow.Post(r.ctx); err != nil {
		t.Fatal(err)
	}
	if r.flow.PanelSubmitted(panel) {
		t.Error("the next match must start with nothing submitted")
	}
}

func TestCommitAnywayGoesAheadWithoutTheMissingVolunteers(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	_, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1})
	r.must(err)
	submitted, err := r.flow.ConnectPanel(scoring.Blue)
	r.must(err)
	_, err = r.flow.ConnectPanel(scoring.Red)
	r.must(err)
	r.must(r.flow.Load(r.ctx, "qm1", false, nil))
	r.run()
	r.must(r.flow.SubmitPanel(submitted))

	// The red scorer walked away and the head referee never confirmed.
	if _, err := r.flow.Commit(r.ctx, ""); !errors.Is(err, event.ErrConflict) {
		t.Fatalf("plain commit with volunteers missing: %v", err)
	}
	result, missing, err := r.flow.CommitAnyway(r.ctx, "")
	r.must(err)
	want := []string{"Only 0/1 red scoring tablets have submitted", "The head referee has not confirmed the score"}
	if !slices.Equal(missing, want) {
		t.Errorf("missing = %q, want %q", missing, want)
	}
	if result.ConfirmedBy != "" {
		t.Errorf("result says %q confirmed it", result.ConfirmedBy)
	}
	if _, err := r.flow.Post(r.ctx); err != nil {
		t.Fatal(err)
	}
}

func TestBroadcastScorePrivacyAndSilentPost(t *testing.T) {
	rig := newRig(t, filepath.Join(t.TempDir(), "broadcast.db"))
	rig.addTeams(6)
	_, err := rig.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 1})
	rig.must(err)
	rig.must(rig.flow.Load(rig.ctx, "qm1", false, nil))
	rig.run()
	frozen := rig.flow.PublicState().Live.Red.Score
	rig.must(rig.flow.ApplyScore(rig.ctx, adjustFuel(scoring.Red, frc2026.ShiftEndgame, 20)))
	if rig.flow.PublicState().Live.Red.Score != frozen {
		t.Fatal("review score leaked")
	}
	posted := make(chan string, 1)
	rig.flow.cfg.OnPosted = func(matchKey string) { posted <- matchKey }
	rig.must(rig.flow.Confirm(rig.ctx, "headref"))
	_, err = rig.flow.Commit(rig.ctx, "")
	rig.must(err)
	_, err = rig.flow.PostWithoutDisplay(rig.ctx)
	rig.must(err)
	select {
	case matchKey := <-posted:
		t.Fatalf("silent post revealed %s", matchKey)
	default:
	}
	if live := rig.flow.PublicState().Live; live.MatchKey != "qm2" || live.Red.Score != 0 || live.Blue.Score != 0 {
		t.Fatalf("new match score: %+v", live)
	}
}
