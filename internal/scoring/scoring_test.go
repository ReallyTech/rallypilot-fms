package scoring

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
)

var (
	redTeams  = [3]int{254, 1678, 1114}
	blueTeams = [3]int{971, 118, 2056}
)

func testRules() Rules {
	game := frc2026.Game{}
	return Rules{
		Game: game, Options: game.DefaultOptions(), Timeline: game.DefaultTimeline(),
		MinorFoulPoints: 5, MajorFoulPoints: 15, RuleModule: game,
	}
}

func open(t *testing.T, carried map[int]bool) *Session {
	t.Helper()
	s := NewSession()
	if err := s.Begin("qm1", redTeams, blueTeams, carried, testRules()); err != nil {
		t.Fatal(err)
	}
	return s
}

// addFoul adds a foul and fills in its team and rule.
func addFoul(s *Session, a Alliance, major bool, team int, rule string) error {
	id, err := s.AddFoul(a, major)
	if err != nil || (team == 0 && rule == "") {
		return err
	}
	return s.UpdateFoul(id, FoulChange{Major: major, Team: team, Rule: rule})
}

func adjustFuel(s *Session, a Alliance, delta int) error {
	args, err := json.Marshal(map[string]int{"shift": 0, "delta": delta})
	if err != nil {
		return err
	}
	return s.ApplySeason("adjust_fuel", a, args, 0)
}

func sensor(s *Session, total int, elapsed time.Duration) error {
	args, err := json.Marshal(map[string]int{"total": total})
	if err != nil {
		return err
	}
	return s.ApplySeason("fuel_sensor", Red, args, elapsed)
}

func TestCommandsRefusedWhenClosed(t *testing.T) {
	s := NewSession()
	for name, err := range map[string]error{
		"season":  adjustFuel(s, Red, 1),
		"foul":    addFoul(s, Red, false, 0, ""),
		"update":  s.UpdateFoul(1, FoulChange{}),
		"remove":  s.RemoveFoul(1),
		"card":    s.SetCard(254, CardRed),
		"confirm": s.Confirm("ref"),
	} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if live := s.Live(); live.Open || live.State != nil || live.Cards == nil {
		t.Errorf("closed live = %+v", live)
	}
	if data := s.BeginTeleop(true); data != "" {
		t.Errorf("game data with no match = %q", data)
	}
}

func TestInvalidInputRefused(t *testing.T) {
	s := open(t, nil)
	for name, err := range map[string]error{
		"season":     adjustFuel(s, "green", 1),
		"foul":       addFoul(s, "green", false, 0, ""),
		"no foul":    s.UpdateFoul(99, FoulChange{}),
		"no remove":  s.RemoveFoul(99),
		"wrong team": addFoul(s, Red, false, 971, ""),
		"long rule":  addFoul(s, Red, false, 0, "G12345678901234567"),
		"card":       s.SetCard(254, "green"),
		"team":       s.SetCard(9999, CardRed),
	} {
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestLiveTotalsFollowEdits(t *testing.T) {
	s := open(t, nil)
	if err := adjustFuel(s, Red, 10); err != nil {
		t.Fatal(err)
	}
	for _, major := range []bool{true, false, false} {
		if err := addFoul(s, Blue, major, 0, ""); err != nil {
			t.Fatal(err)
		}
	}
	live := s.Live()
	if !live.Open || live.MatchKey != "qm1" || live.SeasonID != frc2026.ID {
		t.Errorf("live = %+v", live)
	}
	if live.Red.Score != 10+15+2*5 || live.Red.FoulPoints != 25 || live.Red.OpponentMajorFoulPoints != 15 {
		t.Errorf("red = %+v", live.Red)
	}
	if live.Red.RankingPoints != 3 || live.Blue.RankingPoints != 0 {
		t.Errorf("rp red %d blue %d", live.Red.RankingPoints, live.Blue.RankingPoints)
	}
}

func TestManualCorrectionSurvivesSensor(t *testing.T) {
	s := open(t, nil)
	if err := sensor(s, 5, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := adjustFuel(s, Red, -2); err != nil {
		t.Fatal(err)
	}
	if err := sensor(s, 8, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := s.Live().Red.Details["autoFuelPoints"]; got != 6 {
		t.Errorf("auto fuel = %v, want 6", got)
	}
}

func TestConfirmationLocksEditsButNotSensors(t *testing.T) {
	s := open(t, nil)
	for range 2 {
		if _, err := s.AddFoul(Blue, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Confirm("headref"); err != nil {
		t.Fatal(err)
	}
	if err := sensor(s, 1, 164*time.Second); err != nil {
		t.Fatal(err)
	}
	if s.ConfirmedBy() != "headref" {
		t.Error("sensor update must keep confirmation")
	}
	edits := map[string]func() error{
		"season": func() error { return adjustFuel(s, Red, 1) },
		"foul":   func() error { return addFoul(s, Red, false, 0, "") },
		"rule":   func() error { return s.UpdateFoul(1, FoulChange{Rule: "G1"}) },
		"remove": func() error { return s.RemoveFoul(2) },
		"card":   func() error { return s.SetCard(254, CardYellow) },
	}
	for name, edit := range edits {
		if err := edit(); !errors.Is(err, ErrConfirmed) {
			t.Errorf("%s after confirmation: got %v, want ErrConfirmed", name, err)
		}
	}
	if s.ConfirmedBy() != "headref" {
		t.Error("a refused edit must keep confirmation")
	}
	if err := s.Unconfirm(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range edits {
		if err := edit(); err != nil {
			t.Errorf("%s after withdrawing: %v", name, err)
		}
	}
}
func TestSecondYellowBecomesRed(t *testing.T) {
	s := open(t, map[int]bool{254: true})
	if err := s.SetCard(254, CardYellow); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCard(1678, CardYellow); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Document()
	if err != nil {
		t.Fatal(err)
	}
	if doc.Cards["254"] != CardRed || doc.Cards["1678"] != CardYellow {
		t.Errorf("cards = %v", doc.Cards)
	}
	if err := s.SetCard(1678, CardNone); err != nil {
		t.Fatal(err)
	}
	if doc, _ := s.Document(); doc.Cards["1678"] != CardNone {
		t.Error("clearing a card must remove it")
	}
}

func TestBeginTeleopAsksTheGame(t *testing.T) {
	s := open(t, nil)
	if err := adjustFuel(s, Blue, 3); err != nil {
		t.Fatal(err)
	}
	if data := s.BeginTeleop(true); data != "B" {
		t.Errorf("game data = %q", data)
	}
}

func TestDocumentIsACopy(t *testing.T) {
	s := open(t, nil)
	if err := addFoul(s, Red, false, 254, "G401"); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Document()
	if err != nil {
		t.Fatal(err)
	}
	doc.FoulList[0].Rule = "changed"
	doc.Cards["x"] = CardRed
	again, err := s.Document()
	if err != nil {
		t.Fatal(err)
	}
	if again.FoulList[0].Rule != "G401" || len(again.Cards) != 0 {
		t.Errorf("document shares memory with the session: %+v", again)
	}
}

func TestRestoreBringsBackDraft(t *testing.T) {
	first := open(t, nil)
	if err := addFoul(first, Red, false, 254, "G401"); err != nil {
		t.Fatal(err)
	}
	doc, err := first.Document()
	if err != nil {
		t.Fatal(err)
	}
	doc.Cards = nil

	s := NewSession()
	if err := s.Restore("qm2", redTeams, blueTeams, doc, nil, testRules(), "headref"); err != nil {
		t.Fatal(err)
	}
	live := s.Live()
	if !live.Open || live.MatchKey != "qm2" || !live.Confirmed || len(live.FoulList) != 1 || live.Fouls.Red.Minor != 1 {
		t.Errorf("live = %+v", live)
	}
	if live.Cards == nil {
		t.Error("cards must not be nil")
	}
	doc.Season = json.RawMessage(`[]`)
	if err := s.Restore("qm2", redTeams, blueTeams, doc, nil, testRules(), ""); err == nil {
		t.Error("restored a score that cannot be read")
	}
}

func TestCloseClears(t *testing.T) {
	s := open(t, nil)
	s.Close()
	if live := s.Live(); live.Open || live.MatchKey != "" {
		t.Errorf("live = %+v", live)
	}
}

func TestDocumentTotalsAndBreakdown(t *testing.T) {
	s := open(t, nil)
	if err := adjustFuel(s, Red, 12); err != nil {
		t.Fatal(err)
	}
	if err := addFoul(s, Blue, true, 0, "G402"); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Document()
	if err != nil {
		t.Fatal(err)
	}
	rules := testRules()
	totals, err := rules.Totals(doc)
	if err != nil {
		t.Fatal(err)
	}
	if totals.Red.Score != 27 || totals.Blue.Score != 0 {
		t.Errorf("totals = %+v", totals)
	}
	breakdown, err := rules.Breakdown(doc, Blue, true)
	if err != nil {
		t.Fatal(err)
	}
	if breakdown["majorFoulCount"] != 1 || breakdown["totalPoints"] != 0 {
		t.Errorf("breakdown = %v", breakdown)
	}

	// A playoff disqualification zeroes the alliance, fouls included.
	doc.RedDisqualified = true
	totals, err = rules.Totals(doc)
	if err != nil {
		t.Fatal(err)
	}
	if totals.Red.Score != 0 || !totals.Red.Disqualified || totals.Red.FoulPoints != 0 {
		t.Errorf("disqualified = %+v", totals.Red)
	}
	doc.Season = json.RawMessage(`[]`)
	if _, err := rules.Totals(doc); !errors.Is(err, season.ErrInvalid) {
		t.Errorf("bad score: %v", err)
	}
	if _, err := rules.Breakdown(doc, Red, true); !errors.Is(err, season.ErrInvalid) {
		t.Errorf("bad score: %v", err)
	}
}

func TestWinner(t *testing.T) {
	tiebreaks := func(values ...int) []season.Tiebreak {
		named := []string{"auto_fuel", "tower_points"}
		breaks := make([]season.Tiebreak, len(values))
		for i, value := range values {
			breaks[i] = season.Tiebreak{Reason: named[i], Value: value}
		}
		return breaks
	}
	for _, c := range []struct {
		red, blue AllianceTotals
		playoff   bool
		winner    Winner
		reason    string
	}{
		{AllianceTotals{Disqualified: true, Score: 100}, AllianceTotals{}, true, WinnerBlue, ""},
		{AllianceTotals{}, AllianceTotals{Disqualified: true}, false, WinnerRed, ""},
		{AllianceTotals{Score: 1}, AllianceTotals{}, true, WinnerRed, ""},
		{AllianceTotals{}, AllianceTotals{Score: 1}, true, WinnerBlue, ""},
		{AllianceTotals{OpponentMajorFoulPoints: 15}, AllianceTotals{Tiebreaks: tiebreaks(10)}, true, WinnerRed, "major_fouls"},
		{AllianceTotals{Tiebreaks: tiebreaks(1, 0)}, AllianceTotals{Tiebreaks: tiebreaks(0, 10)}, true, WinnerRed, "auto_fuel"},
		{AllianceTotals{Tiebreaks: tiebreaks(0, 15)}, AllianceTotals{Tiebreaks: tiebreaks(0, 20)}, true, WinnerBlue, "tower_points"},
		{AllianceTotals{Disqualified: true}, AllianceTotals{Disqualified: true}, false, WinnerTie, ""},
		{AllianceTotals{Tiebreaks: tiebreaks(10)}, AllianceTotals{Tiebreaks: tiebreaks(0)}, false, WinnerTie, ""},
	} {
		var draw *PlayoffDraw
		if c.playoff {
			draw = &PlayoffDraw{Seed: 7, MatchKey: "sf1m1"}
		}
		winner, reason := DetermineWinner(MatchTotals{Red: c.red, Blue: c.blue}, draw)
		if winner != c.winner || reason != c.reason {
			t.Errorf("%+v got %s %s", c, winner, reason)
		}
	}

	// A playoff tie nothing scored breaks goes to the draw: never a tie, the same
	// answer every time for one match, and both sides win some draws.
	level := MatchTotals{}
	wins := map[Winner]int{}
	for match := 1; match <= 40; match++ {
		draw := &PlayoffDraw{Seed: 7, MatchKey: fmt.Sprintf("m%d", match)}
		winner, reason := DetermineWinner(level, draw)
		again, _ := DetermineWinner(level, draw)
		if winner == WinnerTie || reason != ReasonRandomDraw || again != winner {
			t.Fatalf("draw for m%d: %s %s, then %s", match, winner, reason, again)
		}
		wins[winner]++
	}
	if wins[WinnerRed] == 0 || wins[WinnerBlue] == 0 {
		t.Errorf("draws always went one way: %v", wins)
	}
}

func TestRankings(t *testing.T) {
	columns := []season.RankingColumn{{Key: "first"}, {Key: "second"}}
	own := func(rp, score int, values ...int) AllianceTotals {
		return AllianceTotals{RankingPoints: rp, Score: score, RankingValues: values}
	}
	for _, c := range []struct{ a, b AllianceTotals }{
		{own(1, 0, 0, 0), own(0, 0, 0, 0)},
		{own(0, 0, 2, 0), own(0, 0, 1, 0)},
		{own(0, 0, 0, 2), own(0, 0, 0, 1)},
	} {
		entries := []TeamMatch{{Team: 1, Own: c.a}, {Team: 2, Own: c.b}}
		r := ComputeRankings(entries, []int{2, 1, 3}, columns, 1)
		if r[0].Team != 1 || r[2].Team != 3 {
			t.Fatal(r)
		}
	}
	entries := []TeamMatch{
		{Team: 1, Own: own(3, 10, 100, 20)},
		{Team: 1, Disqualified: true, Own: own(9, 100, 500, 500)},
		{Team: 2, Own: own(3, 10, 60, 0)},
	}
	r := ComputeRankings(entries, []int{3, 1, 2}, columns, 3)
	if r[0].Team != 2 || r[1].Played != 2 || r[1].Disqualifications != 1 || r[1].RankingPoints != 3 || r[1].Wins != 1 || r[1].RankingScore != 1.5 {
		t.Fatal(r)
	}
	if r[1].Averages["first"] != 50 || r[1].Averages["second"] != 10 {
		t.Fatal(r[1])
	}
	teams := []int{1, 2, 3, 4, 5, 6}
	base := ComputeRankings(nil, teams, columns, 0)
	changed := false
	for seed := int64(0); seed < 30; seed++ {
		got := ComputeRankings(nil, teams, columns, seed)
		if got[0].Team != base[0].Team {
			changed = true
		}
		reverse := ComputeRankings(nil, []int{6, 5, 4, 3, 2, 1}, columns, seed)
		for i, ranking := range got {
			if ranking.Rank != i+1 || ranking.Team != reverse[i].Team {
				t.Fatal(got, reverse)
			}
		}
	}
	if !changed {
		t.Fatal("seed never changes order")
	}
	r = ComputeRankings([]TeamMatch{{Team: 1}, {Team: 1, Opponent: AllianceTotals{Score: 1}}}, []int{1}, columns, 0)
	if r[0].Ties != 1 || r[0].Losses != 1 {
		t.Fatal(r)
	}
}

func TestFoulListCountsAndEdits(t *testing.T) {
	s := open(t, nil)
	for range 2 {
		if _, err := s.AddFoul(Red, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.UpdateFoul(2, FoulChange{Major: true, Team: 1678, Rule: "G402"}); err != nil {
		t.Fatal(err)
	}
	live := s.Live()
	if live.Fouls.Red != (AllianceFouls{Minor: 1, Major: 1}) || live.Blue.FoulPoints != 20 {
		t.Fatalf("after edit: fouls %+v blue %+v", live.Fouls.Red, live.Blue)
	}
	if foul := live.FoulList[1]; foul.ID != 2 || foul.Team != 1678 || foul.Rule != "G402" || !foul.Major {
		t.Errorf("edited foul = %+v", foul)
	}
	// G206 gives no minor foul credit and costs the bonus ranking points.
	if err := s.UpdateFoul(1, FoulChange{Rule: "G206"}); err != nil {
		t.Fatal(err)
	}
	live = s.Live()
	if live.Fouls.Red.Minor != 0 || !live.Red.NoBonusRP {
		t.Errorf("after G206: fouls %+v red %+v", live.Fouls.Red, live.Red)
	}
	if err := s.RemoveFoul(1); err != nil {
		t.Fatal(err)
	}
	if id, err := s.AddFoul(Blue, false); err != nil || id != 3 {
		t.Errorf("new foul id = %d, %v; ids must not be reused", id, err)
	}
	if live := s.Live(); len(live.FoulList) != 2 || live.FoulList[0].ID != 2 {
		t.Errorf("list = %+v", live.FoulList)
	}
}

func TestRestoreFillsFoulsCountedBeforeTheList(t *testing.T) {
	first := open(t, nil)
	doc, err := first.Document()
	if err != nil {
		t.Fatal(err)
	}
	doc.Fouls = Fouls{Red: AllianceFouls{Minor: 2}, Blue: AllianceFouls{Major: 1}}
	doc.FoulList = []Foul{{Alliance: Red, Team: 254, Rule: "G401"}}
	s := NewSession()
	if err := s.Restore("qm1", redTeams, blueTeams, doc, nil, testRules(), ""); err != nil {
		t.Fatal(err)
	}
	live := s.Live()
	if len(live.FoulList) != 3 || live.Fouls != doc.Fouls {
		t.Fatalf("restored list %+v counts %+v", live.FoulList, live.Fouls)
	}
	if live.FoulList[0].ID != 1 || live.FoulList[0].Rule != "G401" || live.FoulList[2].ID != 3 || !live.FoulList[2].Major {
		t.Errorf("restored list = %+v", live.FoulList)
	}
}

func TestPanelsSubmitUntilTheNextMatch(t *testing.T) {
	s := open(t, nil)
	red, err := s.ConnectPanel(Red)
	if err != nil {
		t.Fatal(err)
	}
	blue, err := s.ConnectPanel(Blue)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConnectPanel("green"); !errors.Is(err, ErrInvalid) {
		t.Errorf("green panel err = %v", err)
	}
	if err := s.SubmitPanel(red); err != nil {
		t.Fatal(err)
	}
	counts := s.Live().Panels
	if counts.Red != (PanelCount{Connected: 1, Submitted: 1}) || !counts.Waiting() {
		t.Errorf("counts = %+v", counts)
	}
	// A tablet that leaves is no longer waited for.
	s.DisconnectPanel(blue)
	if s.PanelCounts().Waiting() {
		t.Error("still waiting after the blue tablet left")
	}
	if err := s.SubmitPanel(blue); !errors.Is(err, ErrInvalid) {
		t.Errorf("submit after leaving err = %v", err)
	}
	if err := s.Begin("qm2", redTeams, blueTeams, nil, testRules()); err != nil {
		t.Fatal(err)
	}
	if s.PanelSubmitted(red) || !s.PanelCounts().Waiting() {
		t.Error("a new match must clear submissions")
	}
}

func TestCorrectAppliesToStoredScore(t *testing.T) {
	s := open(t, nil)
	if err := adjustFuel(s, Red, 10); err != nil {
		t.Fatal(err)
	}
	if err := addFoul(s, Blue, false, 0, ""); err != nil {
		t.Fatal(err)
	}
	stored, err := s.Document()
	if err != nil {
		t.Fatal(err)
	}
	rules := testRules()

	// No command reads the stored score as it is.
	same, live, err := rules.Correct(stored, redTeams, blueTeams, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(same.Season) != string(stored.Season) || live.Red.Score != 10+5 || live.SeasonID != frc2026.ID {
		t.Errorf("read: season %s, red %+v", same.Season, live.Red)
	}

	args, _ := json.Marshal(map[string]int{"shift": 0, "delta": -3})
	corrected, live, err := rules.Correct(stored, redTeams, blueTeams, "adjust_fuel", Red, args)
	if err != nil {
		t.Fatal(err)
	}
	if live.Red.Score != 7+5 || corrected.Fouls != stored.Fouls || len(corrected.FoulList) != 1 {
		t.Errorf("corrected: red %+v, fouls %+v", live.Red, corrected.Fouls)
	}
	totals, err := rules.Totals(corrected)
	if err != nil || totals.Red.Score != live.Red.Score {
		t.Errorf("saved totals %+v, %v; preview %d", totals.Red, err, live.Red.Score)
	}
	if _, _, err := rules.Correct(stored, redTeams, blueTeams, "no_such_command", Red, nil); err == nil {
		t.Error("unknown command accepted")
	}
}
