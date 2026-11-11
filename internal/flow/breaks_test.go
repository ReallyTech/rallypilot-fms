package flow

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
	"github.com/penguin04172/rallypilot-fms/internal/results"
)

type startedBreak struct {
	seconds      int
	label        string
	nextMatchKey string
}

// breakScreens records the planned breaks Flow starts.
type breakScreens struct {
	started []startedBreak
}

func (s *breakScreens) MatchStarted()       {}
func (s *breakScreens) MatchEnded(bool)     {}
func (s *breakScreens) ResultPosted(string) {}
func (s *breakScreens) MatchLoaded()        {}
func (s *breakScreens) PlannedBreakStarted(seconds int, label, nextMatchKey string) {
	s.started = append(s.started, startedBreak{seconds, label, nextMatchKey})
}

func TestPlannedBreakStartsWhenTheMatchBeforeItPosts(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	screens := &breakScreens{}
	r.flow.cfg.Screens = screens
	r.addTeams(6)
	matches, err := r.generate(event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 3, Seed: 1})
	r.must(err)
	_, err = r.events.AddPlannedBreak(r.ctx, matches[1].Key, 300, "Lunch")
	r.must(err)

	r.playMatch(matches[0].Key, 5, 0)
	want := startedBreak{300, "Lunch", matches[1].Key}
	if len(screens.started) != 1 || screens.started[0] != want {
		t.Fatalf("breaks started = %+v, want %+v", screens.started, want)
	}

	// Replaying the match before it does not run the break a second time.
	r.must(r.flow.Load(r.ctx, matches[0].Key, true, nil))
	r.run()
	r.finish()
	if len(screens.started) != 1 {
		t.Fatalf("breaks started after replay = %+v, want only the first", screens.started)
	}
}

func TestScheduleBlockGapBecomesAPlannedBreak(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(6)
	start := time.Date(2026, 11, 14, 9, 0, 0, 0, time.Local)
	spacing := 8 * 60
	matches, err := r.generate(event.ScheduleRequest{
		Type: field.MatchQualification, MatchesPerTeam: 4, Seed: 1,
		Blocks: []event.ScheduleWindow{
			{Start: start, NumMatches: 2, SpacingSecs: spacing},
			// Lunch: the first block ends at 9:16, the next starts at 10:00.
			{Start: start.Add(time.Hour), NumMatches: 10, SpacingSecs: spacing},
		},
	})
	r.must(err)
	breaks, err := r.events.PlannedBreaks(r.ctx)
	r.must(err)
	wantSeconds := int((time.Hour - 2*time.Duration(spacing)*time.Second) / time.Second)
	if len(breaks) != 1 || breaks[0].BeforeMatchKey != matches[2].Key || breaks[0].Seconds != wantSeconds {
		t.Fatalf("planned breaks = %+v, want one of %d s before %s", breaks, wantSeconds, matches[2].Key)
	}
}

func TestTimedPlayoffsLeaveRoomForTheirBreaks(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "e.db"))
	r.addTeams(12)
	alliances := make([]event.Alliance, 4)
	for i := range alliances {
		alliances[i] = event.Alliance{Seed: i + 1, Picks: []int{1000 + 3*i, 1001 + 3*i, 1002 + 3*i}}
	}
	r.must(r.results.SaveAlliances(r.ctx, alliances))

	planned, breaks, err := results.PlanPlayoffs(playoff.FormatDouble, len(alliances))
	r.must(err)
	start := time.Date(2026, 11, 15, 13, 0, 0, 0, time.Local)
	interval := 10 * time.Minute
	_, err = r.results.GeneratePlayoffs(r.ctx, playoff.FormatDouble, &results.PlayoffTiming{
		Start: start, Interval: interval, Breaks: breaks,
	})
	r.must(err)

	breakBefore := map[string]int{}
	for _, b := range breaks {
		breakBefore[b.BeforeMatchKey] = b.Seconds
	}
	if len(breakBefore) == 0 {
		t.Fatal("no default breaks planned")
	}
	at := start
	for _, match := range planned {
		at = at.Add(time.Duration(breakBefore[match.Key]) * time.Second)
		stored, err := event.GetMatch(r.ctx, r.db, match.Key)
		r.must(err)
		if stored.ScheduledTime != at.Unix() {
			t.Errorf("%s at %s, want %s", match.Key, time.Unix(stored.ScheduledTime, 0), at)
		}
		at = at.Add(interval)
	}
	saved, err := r.events.PlannedBreaks(r.ctx)
	r.must(err)
	if len(saved) != len(breaks) {
		t.Errorf("saved %d breaks, want %d", len(saved), len(breaks))
	}

	// New alliances throw the bracket away, and its breaks with it.
	r.must(r.results.SaveAlliances(r.ctx, alliances))
	saved, err = r.events.PlannedBreaks(r.ctx)
	r.must(err)
	if len(saved) != 0 {
		t.Errorf("breaks left after the bracket was cleared: %+v", saved)
	}
}
