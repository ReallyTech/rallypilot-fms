package nexus_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/nexus"
	"github.com/penguin04172/rallypilot-fms/internal/nexus/fakenexus"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

// fakeField is the match on the field, as the flow would report it.
type fakeField struct {
	mu       sync.Mutex
	match    event.Match
	open     bool
	refuse   error
	replaced [][field.NumStations]int
}

func (f *fakeField) LineupMatch() (event.Match, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.match, f.open
}

func (f *fakeField) ReplaceLineup(_ context.Context, key string, teams [field.NumStations]int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return f.refuse
	}
	f.match.Teams = teams
	f.replaced = append(f.replaced, teams)
	return nil
}

func (f *fakeField) replacements() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.replaced)
}

type harness struct {
	t       *testing.T
	ctx     context.Context
	db      *sql.DB
	site    *fakenexus.Server
	field   *fakeField
	service *nexus.Service
}

func start(t *testing.T, settings nexus.Settings, prepare func(*harness)) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "fms.db"))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, ctx: ctx, db: db, site: fakenexus.Start("2026demo"), field: &fakeField{}}
	for _, match := range []struct {
		key, kind, label, setKey, winner string
		number, setMatch                 int
	}{
		{"pm2", "practice", "Practice 2", "", "", 2, 0},
		{"qm7", "qualification", "Qualification 7", "", "blue", 7, 0},
		{"u9m1", "playoff", "U9", "u9", "", 9, 1},
		{"f1m2", "playoff", "Final-2", "f1", "", 15, 2},
	} {
		if _, err := db.ExecContext(ctx, `INSERT INTO matches (match_key, match_type, number, label, scheduled_time,
			teams, surrogates, set_key, set_match, winner) VALUES (?, ?, ?, ?, 0, '[0,0,0,0,0,0]',
			'[false,false,false,false,false,false]', ?, ?, ?)`,
			match.key, match.kind, match.number, match.label, match.setKey, match.setMatch, match.winner); err != nil {
			t.Fatal(err)
		}
	}
	if prepare != nil {
		prepare(h)
	}
	settings.EventCode = "2026demo"
	if err := nexus.SaveSettings(ctx, db, settings); err != nil {
		t.Fatal(err)
	}
	h.service = nexus.NewService(nexus.Config{
		DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Client: nexus.NewClient(h.site.URL(), nil), Field: h.field,
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.service.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		h.site.Close()
		db.Close()
	})
	return h
}

func (h *harness) waitFor(what string, ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s: %+v", what, h.service.Status())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMatchNames(t *testing.T) {
	for _, test := range []struct {
		match event.Match
		want  string
	}{
		{event.Match{Type: field.MatchPractice, Number: 3}, "Practice 3"},
		{event.Match{Type: field.MatchQualification, Number: 24}, "Qualification 24"},
		{event.Match{Type: field.MatchPlayoff, Number: 8, SetKey: "l3", SetMatch: 1}, "Playoff 8"},
		{event.Match{Type: field.MatchPlayoff, Number: 15, SetKey: "f1", SetMatch: 2}, "Final 2"},
	} {
		if got := nexus.MatchName(test.match); got != test.want {
			t.Errorf("%+v: %q, want %q", test.match, got, test.want)
		}
	}
}

func TestAutoQueueSendsFieldEvents(t *testing.T) {
	h := start(t, nexus.Settings{Enabled: true, AutoQueue: true, AutoQueueKey: "fake-auto-queue-key"}, nil)
	h.waitFor("settings read", func() bool { return h.service.Status().AutoQueue.Enabled })
	h.service.MatchStarted("qm7")
	h.service.MatchPosted("qm7")
	h.service.BreakStarted(600)
	h.service.BreakEnded()
	h.service.MatchStarted("f1m2")
	h.waitFor("five events", func() bool { return len(h.site.Events()) == 5 })
	events := h.site.Events()
	want := []nexus.AutoQueueEvent{
		{Event: "match-start", Match: "Qualification 7", MatchNumber: 7},
		{Event: "post-scores", Match: "Qualification 7", MatchNumber: 7, Winner: "blue"},
		{Event: "break-start", DurationSec: 600},
		{Event: "break-end"},
		{Event: "match-start", Match: "Final 2", MatchNumber: 2},
	}
	for i := range want {
		if events[i] != want[i] {
			t.Errorf("event %d: %+v, want %+v", i, events[i], want[i])
		}
	}
	h.waitFor("last result", func() bool { return h.service.Status().AutoQueue.Match == "Final 2" })
	if status := h.service.Status().AutoQueue; !status.OK || status.Reply != "Updated queuing status" {
		t.Fatalf("status %+v", status)
	}
}

func TestAutoQueueOffSendsNothing(t *testing.T) {
	h := start(t, nexus.Settings{Enabled: true}, nil)
	h.waitFor("settings read", func() bool { return h.service.Status().Enabled })
	h.service.MatchStarted("qm7")
	time.Sleep(200 * time.Millisecond)
	if events := h.site.Events(); len(events) != 0 {
		t.Fatalf("sent %+v", events)
	}
}

func TestRefusedAutoQueueKeyIsReported(t *testing.T) {
	h := start(t, nexus.Settings{Enabled: true, AutoQueue: true, AutoQueueKey: "stale"}, nil)
	h.waitFor("settings read", func() bool { return h.service.Status().AutoQueue.Enabled })
	h.service.BreakEnded()
	h.waitFor("failure", func() bool { return h.service.Status().AutoQueue.AtMs != 0 })
	if status := h.service.Status().AutoQueue; status.OK || !strings.Contains(status.Reply, "refused") {
		t.Fatalf("status %+v", status)
	}
}

func lineupSettings() nexus.Settings {
	return nexus.Settings{Enabled: true, APIKey: "fake-api-key", Lineups: true}
}

func TestPracticeLineupIsApplied(t *testing.T) {
	h := start(t, lineupSettings(), func(h *harness) {
		h.field.match = event.Match{Key: "pm2", Type: field.MatchPractice, Number: 2, Label: "Practice 2",
			Teams: [field.NumStations]int{1, 2, 3, 4, 5, 6}}
		h.field.open = true
		h.site.Status.Matches = []nexus.Match{{
			Label:     "Practice 2",
			RedTeams:  []*string{fakenexus.Team(254), fakenexus.Team(1678), nil},
			BlueTeams: []*string{fakenexus.Team(971), fakenexus.Team(118), fakenexus.Team(148)},
		}}
	})
	h.waitFor("lineup applied", func() bool { return h.service.Status().Lineup.State == nexus.LineupSynced })
	match, _ := h.field.LineupMatch()
	if match.Teams != [field.NumStations]int{254, 1678, 0, 971, 118, 148} {
		t.Fatalf("teams %v", match.Teams)
	}
	// Another poll with the same lineup changes nothing.
	h.service.Refresh()
	time.Sleep(200 * time.Millisecond)
	if n := h.field.replacements(); n != 1 {
		t.Fatalf("replaced %d times", n)
	}
}

func TestLineupChangedByHandIsLeftAlone(t *testing.T) {
	h := start(t, lineupSettings(), func(h *harness) {
		h.field.match = event.Match{Key: "pm2", Type: field.MatchPractice, Number: 2, Teams: [field.NumStations]int{1, 2, 3, 4, 5, 6}}
		h.field.open = true
		h.site.Status.Matches = []nexus.Match{{Label: "Practice 2", RedTeams: []*string{fakenexus.Team(254)}}}
		if _, err := h.db.ExecContext(h.ctx, `INSERT INTO nexus_manual_lineups (match_key) VALUES ('pm2')`); err != nil {
			h.t.Fatal(err)
		}
	})
	h.waitFor("manual", func() bool { return h.service.Status().Lineup.State == nexus.LineupManual })
	if n := h.field.replacements(); n != 0 {
		t.Fatalf("replaced %d times", n)
	}
	if err := h.service.FollowNexusLineup(h.ctx, "pm2"); err != nil {
		t.Fatal(err)
	}
	h.waitFor("synced again", func() bool { return h.service.Status().Lineup.State == nexus.LineupSynced })
}

func TestPlayoffBackupNeedsConfirmation(t *testing.T) {
	refusal := messages.Wrap(event.ErrBackupConfirmation, "flow.backup_confirm", "team", 9999)
	h := start(t, lineupSettings(), func(h *harness) {
		h.field.match = event.Match{Key: "u9m1", Type: field.MatchPlayoff, Number: 9, SetKey: "u9", SetMatch: 1,
			Teams: [field.NumStations]int{1, 2, 3, 4, 5, 6}}
		h.field.open = true
		h.field.refuse = refusal
		h.site.Status.Matches = []nexus.Match{{Label: "Playoff 9", RedTeams: []*string{fakenexus.Team(9999)}}}
	})
	h.waitFor("error", func() bool { return h.service.Status().Lineup.State == nexus.LineupError })
	if message := h.service.Status().Lineup.Message; !strings.Contains(message, "9999") {
		t.Fatalf("message %q", message)
	}
}

func TestQualificationLineupIsNotTouched(t *testing.T) {
	h := start(t, lineupSettings(), func(h *harness) {
		h.field.match = event.Match{Key: "qm7", Type: field.MatchQualification, Number: 7}
		h.field.open = true
		h.site.Status.Matches = []nexus.Match{{Label: "Qualification 7", RedTeams: []*string{fakenexus.Team(254)}}}
	})
	h.waitFor("read", func() bool { return h.service.Status().LastFetchMs != 0 })
	if state := h.service.Status().Lineup.State; state != nexus.LineupNone || h.field.replacements() != 0 {
		t.Fatalf("state %q", state)
	}
}

func TestPublicDataForPitScreens(t *testing.T) {
	h := start(t, lineupSettings(), func(h *harness) {
		queuing := "Qualification 7"
		queueAt := int64(1795400000000)
		h.site.Status.NowQueuing = &queuing
		replayOf := "Qualification 7"
		h.site.Status.Matches = []nexus.Match{
			{Label: "Qualification 7", Status: "On field"},
			{Label: "Qualification 7 Replay", ReplayOf: &replayOf, Status: "Now queuing", Times: nexus.MatchTimes{EstimatedQueueTime: &queueAt}},
			{Label: "Final 2", Status: "Queuing soon"},
		}
		h.site.Status.Announcements = []nexus.Announcement{{ID: "a1", Announcement: "Lunch at noon", PostedTime: 5}}
		h.site.Pits["254"] = "B3"
	})
	h.waitFor("read", func() bool { return h.service.Status().LastFetchMs != 0 })
	public, err := h.service.Public(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !public.Enabled || public.NowQueuing != "Qualification 7" || public.Pits["254"] != "B3" ||
		len(public.Announcements) != 1 || public.Announcements[0].Text != "Lunch at noon" {
		t.Fatalf("public %+v", public)
	}
	if q := public.Queue["qm7"]; q.Status != "Now queuing" || q.EstimatedQueueTime == nil {
		t.Fatalf("qm7 %+v", q)
	}
	if q := public.Queue["f1m2"]; q.Status != "Queuing soon" {
		t.Fatalf("f1m2 %+v", q)
	}
}

func TestWrongAPIKeyIsReported(t *testing.T) {
	settings := lineupSettings()
	settings.APIKey = "wrong"
	h := start(t, settings, nil)
	h.waitFor("error", func() bool { return h.service.Status().FetchError != "" })
	if public, _ := h.service.Public(h.ctx); len(public.Queue) != 0 {
		t.Fatalf("public %+v", public)
	}
}

func TestSettingsCheck(t *testing.T) {
	for _, settings := range []nexus.Settings{
		{Enabled: true, EventCode: "2026 TW"},
		{Enabled: true, EventCode: "2026tw", AutoQueue: true},
		{Enabled: true, EventCode: "2026tw", Lineups: true},
	} {
		if settings.Check() == nil {
			t.Errorf("%+v passed", settings)
		}
	}
	if err := (nexus.Settings{Enabled: true, EventCode: "2026tw"}).Check(); err != nil {
		t.Errorf("plain: %v", err)
	}
}

func TestDeclinedAutoQueueEventIsNotAFault(t *testing.T) {
	h := start(t, nexus.Settings{Enabled: true, AutoQueue: true, AutoQueueKey: "fake-auto-queue-key"}, func(h *harness) {
		h.site.Decline = "Failed to handle break-end event: Did not advance queue because no match was on deck"
	})
	h.waitFor("settings read", func() bool { return h.service.Status().AutoQueue.Enabled })
	h.service.BreakEnded()
	h.waitFor("reply", func() bool { return h.service.Status().AutoQueue.AtMs != 0 })
	status := h.service.Status().AutoQueue
	if status.OK || !status.Declined || !strings.Contains(status.Reply, "no match was on deck") {
		t.Fatalf("status %+v", status)
	}
}
