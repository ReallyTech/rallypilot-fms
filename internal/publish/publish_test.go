package publish

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

type rig struct {
	t       *testing.T
	ctx     context.Context
	db      *sql.DB
	events  *event.Store
	results *results.Service
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &rig{t: t, ctx: ctx, db: db, events: event.NewStore(db), results: results.NewService(db)}
	teams := make([]event.Team, 6)
	for i := range teams {
		teams[i] = event.Team{Number: 100 + i, Nickname: "Nick"}
	}
	r.must(r.events.SaveTeams(ctx, teams))
	_, err = r.events.GenerateSchedule(ctx, event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 1})
	r.must(err)
	return r
}

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

// commit plays a match on paper: red scores redFuel fuel, and the result is
// confirmed and committed but not posted.
func (r *rig) commit(key string, redFuel int) {
	r.t.Helper()
	match, err := event.GetMatch(r.ctx, r.db, key)
	r.must(err)
	rules, err := results.LoadRules(r.ctx, r.db)
	r.must(err)
	session := scoring.NewSession()
	var red, blue [3]int
	copy(red[:], match.Teams[:3])
	copy(blue[:], match.Teams[3:])
	r.must(session.Begin(key, red, blue, nil, rules))
	args, err := json.Marshal(map[string]int{"shift": 0, "delta": redFuel})
	r.must(err)
	r.must(session.ApplySeason("adjust_fuel", scoring.Red, args, 0))
	doc, err := session.Document()
	r.must(err)
	_, err = r.results.SaveDraft(r.ctx, match, doc, time.Now().Unix())
	r.must(err)
	r.must(r.results.UpdateDraft(r.ctx, doc, "headref"))
	_, err = r.results.Commit(r.ctx, "")
	r.must(err)
}

func (r *rig) build() Document {
	r.t.Helper()
	doc, err := Build(r.ctx, r.db)
	r.must(err)
	return doc
}

func findMatch(t *testing.T, doc Document, key string) Match {
	t.Helper()
	for _, match := range doc.Content.Matches {
		if match.Key == key {
			return match
		}
	}
	t.Fatalf("match %s not in document", key)
	return Match{}
}

func TestDocumentShowsOnlyWhatIsPublic(t *testing.T) {
	r := newRig(t)
	if doc := r.build(); len(doc.Content.Matches) != 0 || len(doc.Content.Teams) != 6 {
		t.Fatalf("before activation: %d matches, %d teams", len(doc.Content.Matches), len(doc.Content.Teams))
	}
	r.must(r.events.ActivateLevel(r.ctx, field.MatchQualification))
	doc := r.build()
	if len(doc.Content.Matches) == 0 || doc.Content.Teams[0].Name != "Team 100" {
		t.Fatalf("after activation: %+v", doc.Content)
	}
	if doc.Event.Year != 2026 || len(doc.Event.RankingColumns) == 0 {
		t.Errorf("event info: %+v", doc.Event)
	}

	r.commit("qm1", 3)
	if match := findMatch(t, r.build(), "qm1"); match.Status != StatusScheduled || match.Alliances.Red.Score != nil {
		t.Fatalf("committed result leaked: %+v", match)
	}

	_, err := r.results.Post(r.ctx)
	r.must(err)
	doc = r.build()
	match := findMatch(t, doc, "qm1")
	if match.Status != StatusCompleted || match.Winner != "red" || match.ScoreBreakdown == nil ||
		match.Alliances.Red.Score == nil || *match.Alliances.Red.Score <= *match.Alliances.Blue.Score {
		t.Fatalf("posted match: %+v", match)
	}
	if match.ScoreBreakdown.Red["totalPoints"] != *match.Alliances.Red.Score {
		t.Errorf("breakdown total %v, score %d", match.ScoreBreakdown.Red["totalPoints"], *match.Alliances.Red.Score)
	}
	if len(doc.Content.Rankings) != 6 || doc.Content.Rankings[0].Values["average_match_points"] == 0 {
		t.Errorf("rankings: %+v", doc.Content.Rankings)
	}

	// The upload format must keep Scoreboard's field names.
	data, err := json.Marshal(doc.Content)
	r.must(err)
	var raw map[string]json.RawMessage
	r.must(json.Unmarshal(data, &raw))
	for _, key := range []string{"playoffType", "teams", "matches", "rankings", "alliances", "awards"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("content has no %q", key)
		}
	}
}

func TestDocumentPublishesAwardsOnlyAfterUpload(t *testing.T) {
	r := newRig(t)
	for _, award := range []event.Award{{Name: "Safety", Team: 100}, {Name: "Volunteer", Person: "Pat"}} {
		_, err := r.events.SaveAward(r.ctx, award)
		r.must(err)
	}
	if awards := r.build().Content.Awards; len(awards) != 0 {
		t.Fatalf("awards before upload: %+v", awards)
	}
	count, err := r.events.PublishAwards(r.ctx)
	r.must(err)
	if awards := r.build().Content.Awards; count != 2 || len(awards) != 2 || awards[0].Name != "Safety" {
		t.Fatalf("awards after upload (%d): %+v", count, awards)
	}
}

// fakeTarget records sends and fails while failures is set.
type fakeTarget struct {
	mu       sync.Mutex
	attempts []Attempt
	failure  error
}

func (f *fakeTarget) Publish(_ context.Context, _ Document, attempt Attempt) (Outcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts = append(f.attempts, attempt)
	if f.failure != nil {
		return Outcome{}, f.failure
	}
	return Outcome{Revision: attempt.LastRevision + 1, Memory: json.RawMessage(`{"sent":true}`)}, nil
}

func (f *fakeTarget) Test(context.Context, Document) (string, error) { return "ok", nil }

func (f *fakeTarget) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.attempts)
}

func (f *fakeTarget) last() Attempt {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attempts[len(f.attempts)-1]
}

func (f *fakeTarget) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failure = err
}

func TestWorkerSendsChangesAndBacksOff(t *testing.T) {
	r := newRig(t)
	target := &fakeTarget{}
	clock := time.Unix(1_800_000_000, 0)
	worker := NewWorker(Config{
		DB: r.db, Log: slog.New(slog.DiscardHandler),
		Targets: map[string]NewTarget{TargetScoreboard: func(Settings) Target { return target }},
		Now:     func() time.Time { return clock },
	})
	round := func() { worker.sendDue(r.ctx) }

	round()
	if target.count() != 0 {
		t.Fatal("a disabled target was sent to")
	}
	r.must(SaveSettings(r.ctx, r.db, Settings{Scoreboard: ScoreboardSettings{
		Enabled: true, BaseURL: "http://scoreboard.test/", EventKey: "2026test", KeyID: "key", Secret: "secret",
	}}))
	round()
	if target.count() != 1 || !target.last().Changes.Has(event.SectionAwards) {
		t.Fatalf("first send should carry everything: %+v", target.attempts)
	}
	round()
	if target.count() != 1 {
		t.Fatal("sent again with nothing new")
	}

	r.must(r.events.ActivateLevel(r.ctx, field.MatchQualification))
	round()
	last := target.last()
	if target.count() != 2 || !last.Changes.Has(event.SectionMatches) || last.Changes.Has(event.SectionTeams) {
		t.Fatalf("second send should carry only matches: %+v", last)
	}
	if string(last.Memory) != `{"sent":true}` || last.LastRevision != 1 {
		t.Errorf("memory and revision not kept: %+v", last)
	}

	// A failed send waits before retrying, and doubles the wait.
	target.fail(errors.New("site down"))
	r.must(event.MarkChanged(r.ctx, r.db, time.Now(), "", event.SectionAwards))
	r.must(event.MarkChanged(r.ctx, r.db, time.Now(), "qm1", event.SectionMatches))
	r.must(event.MarkChanged(r.ctx, r.db, time.Now(), "qm1", event.SectionRankings))
	r.must(event.MarkChanged(r.ctx, r.db, time.Now(), "qm2", event.SectionMatches))
	round()
	round()
	if target.count() != 3 {
		t.Fatalf("retried without waiting: %d sends", target.count())
	}
	clock = clock.Add(retryDelayMin)
	round()
	if target.count() != 4 {
		t.Fatalf("did not retry after the delay: %d sends", target.count())
	}
	statuses, err := worker.Status(r.ctx)
	r.must(err)
	if !statuses[0].Pending || statuses[0].LastError != "site down" || statuses[0].NextAttemptAt == 0 ||
		statuses[0].BehindMatches != 2 {
		t.Errorf("status while failing: %+v", statuses[0])
	}

	// A stopping error waits for something new.
	target.fail(Stop(errors.New("bad key")))
	clock = clock.Add(retryDelayMax)
	round()
	clock = clock.Add(retryDelayMax)
	round()
	if target.count() != 5 {
		t.Fatalf("retried after a stopping error: %d sends", target.count())
	}
	target.fail(nil)
	r.must(worker.SendAll(TargetScoreboard))
	round()
	if target.count() != 6 || !target.last().Changes.Has(event.SectionTeams) {
		t.Fatalf("send all did not send everything: %+v", target.last())
	}
	statuses, err = worker.Status(r.ctx)
	r.must(err)
	if statuses[0].Pending || statuses[0].Stopped || statuses[0].LastError != "" || statuses[0].BehindMatches != 0 {
		t.Errorf("status after recovery: %+v", statuses[0])
	}
}
