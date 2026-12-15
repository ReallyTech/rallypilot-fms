package presentation

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

const shortDwell = 10 * time.Millisecond

func waitFor(t *testing.T, s *Service, want Mode) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for s.State().Audience != want {
		if time.Now().After(deadline) {
			t.Fatalf("mode = %s, want %s", s.State().Audience, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestStartsBlankAndCountsChanges(t *testing.T) {
	s := New(0)
	if s.dwell != DefaultScoreDwell || s.State().Audience != ModeBlank {
		t.Fatalf("new service: %+v, dwell %v", s.State(), s.dwell)
	}
	before := s.State().Revision
	s.SetMessage(Message{Title: "Lunch"})
	if got := s.State(); got.Message.Title != "Lunch" || got.Revision <= before || got.Audience != ModeBlank {
		t.Errorf("after message: %+v", got)
	}
}

func TestResultsNeedAPostedMatch(t *testing.T) {
	s := New(shortDwell)
	for _, mode := range []Mode{ModeResults, "nope", ""} {
		if err := s.SetAudience(mode); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", mode, err)
		}
	}
	if err := s.SetAudience(ModeLogoBackdrop); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAudience(ModePreviewHalf); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAudience(ModeBracket); err != nil {
		t.Fatal(err)
	}
	s.ResultPosted("qm3")
	if got := s.State(); got.Audience != ModeResults || got.ResultMatchKey != "qm3" {
		t.Errorf("after post: %+v", got)
	}
	if err := s.SetAudience(ModeRankings); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAudience(ModeResults); err != nil {
		t.Fatalf("showing the posted result again: %v", err)
	}
	if got := s.State(); got.Audience != ModeResults || got.ResultMatchKey != "qm3" {
		t.Errorf("after showing again: %+v", got)
	}
}

func TestMatchEndHoldsTheScoreThenClears(t *testing.T) {
	s := New(shortDwell)
	s.MatchStarted()
	s.MatchEnded(false)
	if got := s.State().Audience; got != ModeMatch {
		t.Errorf("right after the end = %s", got)
	}
	waitFor(t, s, ModeBlank)
}

func TestBreakHoldsThenShowsThePreview(t *testing.T) {
	s := New(shortDwell)
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(shortDwell).UnixMilli(), Label: "Lunch"}, true)
	if got := s.State(); got.Audience != ModeBreak || got.Break == nil || !s.BreakRunning() {
		t.Fatalf("during break: %+v", got)
	}
	waitFor(t, s, ModePreview)
	if s.State().Break != nil || s.BreakRunning() {
		t.Errorf("after break: %+v", s.State())
	}
}

func TestBreakCanEndEarlyOrStayOffScreen(t *testing.T) {
	s := New(shortDwell)
	if err := s.SetAudience(ModeBracket); err != nil {
		t.Fatal(err)
	}
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(time.Hour).UnixMilli()}, false)
	if !s.BreakRunning() || s.State().Audience != ModeBracket {
		t.Fatalf("hidden break: %+v", s.State())
	}
	s.EndBreak()
	if s.BreakRunning() || s.State().Audience != ModeBracket {
		t.Errorf("ended: %+v", s.State())
	}
	s.EndBreak() // Ending twice is harmless.
}

func TestAbortClearsAtOnce(t *testing.T) {
	s := New(time.Hour)
	s.MatchStarted()
	s.MatchEnded(true)
	if got := s.State().Audience; got != ModeBlank {
		t.Errorf("after abort = %s", got)
	}
}

func TestNewerChoiceCancelsThePendingClear(t *testing.T) {
	s := New(shortDwell)
	s.MatchStarted()
	s.MatchEnded(false)
	if err := s.SetAudience(ModeBracket); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * shortDwell)
	if got := s.State().Audience; got != ModeBracket {
		t.Errorf("mode = %s, want the operator's choice", got)
	}

	s.MatchStarted()
	s.MatchEnded(false)
	s.MatchStarted()
	time.Sleep(5 * shortDwell)
	if got := s.State().Audience; got != ModeMatch {
		t.Errorf("mode = %s, want the new match", got)
	}
}

func TestPlannedBreakWaitsForThePostedScore(t *testing.T) {
	s := New(shortDwell)
	s.resultHold = 50 * time.Millisecond
	s.ResultPosted("qm5")
	s.PlannedBreakStarted(60, "Lunch", "qm6")
	if got := s.State(); got.Audience != ModeResults || got.Break == nil || got.Break.Label != "Lunch" {
		t.Fatalf("right after posting: %+v", got)
	}
	waitFor(t, s, ModeBreak)
}

func TestPlannedBreakKeepsAnOperatorChoice(t *testing.T) {
	s := New(shortDwell)
	s.resultHold = 20 * time.Millisecond
	s.ResultPosted("qm5")
	s.PlannedBreakStarted(60, "Lunch", "qm6")
	if err := s.SetAudience(ModeRankings); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if got := s.State().Audience; got != ModeRankings {
		t.Fatalf("mode = %s, want the operator's rankings", got)
	}
}

func TestExtendBreakAddsTime(t *testing.T) {
	s := New(shortDwell)
	if err := s.ExtendBreak(time.Minute); !errors.Is(err, ErrInvalid) {
		t.Fatalf("extend with no break: %v", err)
	}
	s.PlannedBreakStarted(60, "Break", "")
	before := s.State().Break.EndsAtMs
	if err := s.ExtendBreak(time.Minute); err != nil {
		t.Fatal(err)
	}
	if after := s.State().Break.EndsAtMs; after-before != time.Minute.Milliseconds() {
		t.Fatalf("extended by %d ms, want one minute", after-before)
	}
}

func TestSwitchesThatAreOffLeaveTheScreen(t *testing.T) {
	s := New(shortDwell)
	rules := DefaultAutoSwitch()
	rules.OnMatchStart, rules.OnMatchEnd, rules.OnResultPost, rules.OnPlannedBreak = false, false, false, false
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAudience(ModeRankings); err != nil {
		t.Fatal(err)
	}
	s.MatchStarted()
	s.MatchEnded(true)
	s.ResultPosted("qm2")
	s.PlannedBreakStarted(60, "Break", "qm3")
	got := s.State()
	if got.Audience != ModeRankings || got.ResultMatchKey != "qm2" || got.Break == nil {
		t.Fatalf("with every switch off: %+v", got)
	}
}

func TestBreakEndShowsTheChosenScreen(t *testing.T) {
	s := New(shortDwell)
	rules := DefaultAutoSwitch()
	rules.AfterBreak = ModeLogo
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(time.Hour).UnixMilli()}, true)
	s.EndBreak()
	if got := s.State().Audience; got != ModeLogo {
		t.Fatalf("after break = %s, want logo", got)
	}

	rules.AfterBreak = ModeLogoBackdrop
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(time.Hour).UnixMilli()}, true)
	s.EndBreak()
	if got := s.State().Audience; got != ModeLogoBackdrop {
		t.Fatalf("after break = %s, want logo_backdrop", got)
	}

	rules.AfterBreak = ModePreviewHalf
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(time.Hour).UnixMilli()}, true)
	s.EndBreak()
	if got := s.State().Audience; got != ModePreviewHalf {
		t.Fatalf("after break = %s, want preview_half", got)
	}
}

func TestLoadShowsTheChosenPreviewSize(t *testing.T) {
	s := New(shortDwell)
	rules := DefaultAutoSwitch()
	rules.OnMatchLoad = true
	rules.LoadPreview = ModePreviewHalf
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	s.MatchLoaded()
	if got := s.State().Audience; got != ModePreviewHalf {
		t.Fatalf("after loading = %s, want preview_half", got)
	}

	// Rules saved before the size existed mean the full page.
	rules.LoadPreview = ""
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	if got := s.AutoSwitch().LoadPreview; got != ModePreview {
		t.Fatalf("load preview = %s, want preview", got)
	}
	s.MatchLoaded()
	if got := s.State().Audience; got != ModePreview {
		t.Fatalf("after loading = %s, want preview", got)
	}
}

func TestLoadShowsThePreviewAfterTheResultHold(t *testing.T) {
	s := New(shortDwell)
	rules := DefaultAutoSwitch()
	rules.OnMatchLoad = true
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	s.resultHold = 30 * time.Millisecond
	s.ResultPosted("qm4")
	s.MatchLoaded()
	if got := s.State().Audience; got != ModeResults {
		t.Fatalf("right after loading = %s, want the result still up", got)
	}
	waitFor(t, s, ModePreview)

	// A planned break that starts with the load takes the screen instead.
	s.ResultPosted("qm5")
	s.MatchLoaded()
	s.PlannedBreakStarted(60, "Break", "qm6")
	waitFor(t, s, ModeBreak)
	time.Sleep(60 * time.Millisecond)
	if got := s.State().Audience; got != ModeBreak {
		t.Fatalf("mode = %s, want the break to stay", got)
	}
}

func TestRulesAreChecked(t *testing.T) {
	s := New(shortDwell)
	bad := []AutoSwitch{
		{AfterBreak: ModeMatch},
		{AfterBreak: ModeLogo, LoadPreview: ModeLogo},
		{AfterBreak: ModeLogo, ScoreDwellSeconds: -1},
		{AfterBreak: ModeLogo, ResultHoldSeconds: maxResultHoldSeconds + 1},
	}
	for _, rules := range bad {
		if err := s.SetAutoSwitch(rules); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", rules, err)
		}
	}
	rules := DefaultAutoSwitch()
	rules.ScoreDwellSeconds, rules.ResultHoldSeconds = 5, 20
	if err := s.SetAutoSwitch(rules); err != nil {
		t.Fatal(err)
	}
	if got := s.AutoSwitch(); got != rules {
		t.Fatalf("rules = %+v, want %+v", got, rules)
	}
}

func TestTimerNotifiesWithoutPolling(t *testing.T) {
	service := New(shortDwell)
	notifications := make(chan string, 16)
	service.OnChange = func(topic string) { notifications <- topic }
	service.MatchStarted()
	<-notifications
	service.MatchEnded(false)
	select {
	case topic := <-notifications:
		if topic != "audienceMode" {
			t.Fatalf("topic %q", topic)
		}
	case <-time.After(time.Second):
		t.Fatal("timer did not notify")
	}
	if service.State().Audience != ModeBlank {
		t.Fatal("timer did not clear screen")
	}
}

func TestBreakHooksHearStartExtendAndRunningOut(t *testing.T) {
	s := New(shortDwell)
	var mu sync.Mutex
	var heard []string
	s.OnBreak = func(running bool, seconds int) {
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, fmt.Sprint(running, " ", seconds))
	}
	heardSoFar := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(heard)
	}
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(10 * time.Minute).UnixMilli(), Label: "Lunch"}, true)
	if err := s.ExtendBreak(5 * time.Minute); err != nil {
		t.Fatal(err)
	}
	// Cut short, the break is not reported as ended.
	s.EndBreak()
	if want := []string{"true 600", "true 900"}; !slices.Equal(heardSoFar(), want) {
		t.Fatalf("heard %q, want %q", heardSoFar(), want)
	}
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(20 * time.Millisecond).UnixMilli(), Label: "Short"}, true)
	deadline := time.Now().Add(2 * time.Second)
	for len(heardSoFar()) < 4 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if want := []string{"true 600", "true 900", "true 0", "false 0"}; !slices.Equal(heardSoFar(), want) {
		t.Fatalf("heard %q, want %q", heardSoFar(), want)
	}
}

func TestStationScreensFollowTheFieldAndTheOperator(t *testing.T) {
	s := New(shortDwell)
	if s.State().Station != StationMatch {
		t.Fatalf("starts on %q", s.State().Station)
	}
	s.StartBreak(BreakTimer{EndsAtMs: time.Now().Add(time.Minute).UnixMilli()}, false)
	if s.State().Station != StationBreak {
		t.Fatalf("break: %q", s.State().Station)
	}
	// Loading a match during the break keeps the countdown up.
	s.MatchLoaded()
	if s.State().Station != StationBreak {
		t.Fatalf("load during break: %q", s.State().Station)
	}
	s.EndBreak()
	if s.State().Station != StationMatch {
		t.Fatalf("after break: %q", s.State().Station)
	}
	s.FieldSignalChanged(StationFieldReset, true)
	if s.State().Station != StationFieldReset {
		t.Fatalf("field reset: %q", s.State().Station)
	}
	// Turning off a signal that is not showing changes nothing.
	s.FieldSignalChanged(StationVolunteers, false)
	if s.State().Station != StationFieldReset {
		t.Fatalf("other signal off: %q", s.State().Station)
	}
	s.FieldSignalChanged(StationFieldReset, false)
	if s.State().Station != StationMatch {
		t.Fatalf("field reset off: %q", s.State().Station)
	}
	if err := s.SetStation(StationLogo); err != nil || s.State().Station != StationLogo {
		t.Fatalf("logo: %v %q", err, s.State().Station)
	}
	s.MatchStarted()
	if s.State().Station != StationMatch {
		t.Fatalf("match start: %q", s.State().Station)
	}
	if err := s.SetStation("disco"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown mode: %v", err)
	}
}
