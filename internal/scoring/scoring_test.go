package scoring

import (
	"errors"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
)

var (
	redTeams  = [3]int{254, 1678, 1114}
	blueTeams = [3]int{971, 118, 2056}
)

func open(t *testing.T, carried map[int]bool) *Session {
	t.Helper()
	s := NewSession()
	s.Begin("qm1", redTeams, blueTeams, carried, frc2026.DefaultThresholds())
	return s
}

func TestCommandsRefusedWhenClosed(t *testing.T) {
	s := NewSession()
	for name, err := range map[string]error{
		"tower":   s.SetTower(Red, false, 0, frc2026.TowerLevel1),
		"fuel":    s.AdjustFuel(Red, frc2026.ShiftAuto, 1),
		"sensor":  s.SetFuelSensor(Red, 1, time.Second),
		"foul":    s.AddFoul(Red, frc2026.Foul{}),
		"card":    s.SetCard(254, CardRed),
		"confirm": s.Confirm("ref"),
	} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestInvalidInputRefused(t *testing.T) {
	s := open(t, nil)
	for name, err := range map[string]error{
		"alliance": s.AdjustFuel("green", frc2026.ShiftAuto, 1),
		"shift":    s.AdjustFuel(Red, frc2026.ShiftCount, 1),
		"level":    s.SetTower(Red, false, 0, "Level9"),
		"robot":    s.SetTower(Red, false, 3, frc2026.TowerLevel1),
		"foul":     s.RemoveFoul(Red, 0),
		"card":     s.SetCard(254, "green"),
		"team":     s.SetCard(9999, CardRed),
	} {
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestLiveTotalsFollowEdits(t *testing.T) {
	s := open(t, nil)
	if err := s.AdjustFuel(Red, frc2026.ShiftAuto, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTower(Red, true, 0, frc2026.TowerLevel3); err != nil {
		t.Fatal(err)
	}
	if err := s.AddFoul(Blue, frc2026.Foul{Major: true, Team: 971, Rule: "G403"}); err != nil {
		t.Fatal(err)
	}
	live := s.Live()
	if !live.Open || live.MatchKey != "qm1" {
		t.Errorf("live = %+v", live)
	}
	if got, want := live.RedSummary.Score, 10+30+15; got != want {
		t.Errorf("red score = %d, want %d", got, want)
	}
}

func TestManualCorrectionSurvivesSensor(t *testing.T) {
	s := open(t, nil)
	if err := s.SetFuelSensor(Red, 5, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.AdjustFuel(Red, frc2026.ShiftAuto, -2); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFuelSensor(Red, 8, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := s.Live().RedSummary.AutoFuelPoints; got != 6 {
		t.Errorf("auto fuel = %d, want 6", got)
	}
}

func TestEditClearsConfirmationButSensorDoesNot(t *testing.T) {
	s := open(t, nil)
	if err := s.Confirm("headref"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFuelSensor(Red, 1, 164*time.Second); err != nil {
		t.Fatal(err)
	}
	if s.ConfirmedBy() != "headref" {
		t.Error("sensor update must keep confirmation")
	}
	if err := s.AdjustFuel(Red, frc2026.ShiftAuto, 1); err != nil {
		t.Fatal(err)
	}
	if s.ConfirmedBy() != "" {
		t.Error("manual edit must clear confirmation")
	}
	if err := s.Confirm("headref"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCard(254, CardYellow); err != nil {
		t.Fatal(err)
	}
	if s.ConfirmedBy() != "" {
		t.Error("card must clear confirmation")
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
	cards := s.Document().Cards
	if cards["254"] != CardRed || cards["1678"] != CardYellow {
		t.Errorf("cards = %v", cards)
	}
	if err := s.SetCard(1678, CardNone); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Document().Cards["1678"]; ok {
		t.Error("clearing a card must remove it")
	}
}

func TestAutoWinnerSetsActiveShifts(t *testing.T) {
	s := open(t, nil)
	if err := s.AdjustFuel(Blue, frc2026.ShiftAuto, 3); err != nil {
		t.Fatal(err)
	}
	if data := s.DecideAutoWinner(true); data != "B" {
		t.Errorf("game data = %q", data)
	}
	doc := s.Document()
	if doc.Red.WonAuto || !doc.Blue.WonAuto {
		t.Errorf("wonAuto red=%v blue=%v", doc.Red.WonAuto, doc.Blue.WonAuto)
	}
}

func TestDocumentIsACopy(t *testing.T) {
	s := open(t, nil)
	if err := s.AddFoul(Red, frc2026.Foul{Team: 254, Rule: "G401"}); err != nil {
		t.Fatal(err)
	}
	doc := s.Document()
	doc.Red.Fouls[0].Rule = "changed"
	doc.Cards["x"] = CardRed
	again := s.Document()
	if again.Red.Fouls[0].Rule != "G401" || len(again.Cards) != 0 {
		t.Errorf("document shares memory with the session: %+v", again)
	}
}

func TestRestoreBringsBackDraft(t *testing.T) {
	s := NewSession()
	doc := Document{Red: frc2026.AllianceScore{Fouls: []frc2026.Foul{{Team: 254, Rule: "G401"}}}}
	s.Restore("qm2", redTeams, blueTeams, doc, nil, frc2026.DefaultThresholds(), "headref")
	live := s.Live()
	if !live.Open || live.MatchKey != "qm2" || !live.Confirmed || len(live.Red.Fouls) != 1 {
		t.Errorf("live = %+v", live)
	}
	if live.Cards == nil {
		t.Error("cards must not be nil")
	}
}

func TestCloseClears(t *testing.T) {
	s := open(t, nil)
	s.Close()
	if live := s.Live(); live.Open || live.MatchKey != "" {
		t.Errorf("live = %+v", live)
	}
}
