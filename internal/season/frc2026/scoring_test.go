package frc2026

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/season"
)

func TestFuel(t *testing.T) {
	for _, won := range []bool{false, true} {
		a := AllianceScore{WonAuto: won}
		for s := ShiftAuto; s < ShiftCount; s++ {
			a.FuelSensor[s] = 10
			a.FuelAdjust[s] = -2
			want := 8
			if !a.ShiftActive(s) {
				want = 0
			}
			if a.ActiveFuel(s) != want {
				t.Fatalf("won %v shift %v", won, s)
			}
		}
		if a.TeleopActiveFuel() != 40 {
			t.Fatal(a.TeleopActiveFuel())
		}
	}
	a := AllianceScore{}
	a.FuelAdjust[ShiftAuto] = -5
	a.ApplySensorCount(10, 0, DefaultTiming())
	if a.FuelCount(ShiftAuto) != 5 {
		t.Fatal(a)
	}
	a.ApplySensorCount(9, 0, DefaultTiming())
	a.ApplySensorCount(15, 0, DefaultTiming())
	if a.FuelCount(ShiftAuto) != 10 {
		t.Fatal(a)
	}
	a.FuelAdjust[ShiftAuto] = -100
	if a.FuelCount(ShiftAuto) != 0 {
		t.Fatal(a)
	}
	before := a
	a.ApplySensorCount(100, -1, DefaultTiming())
	a.ApplySensorCount(100, time.Hour, DefaultTiming())
	if !reflect.DeepEqual(a, before) {
		t.Fatal("invalid time changed score")
	}
}
func TestShiftAt(t *testing.T) {
	timing := DefaultTiming()
	if timing != (Timing{20 * time.Second, 3 * time.Second, 10 * time.Second, 25 * time.Second, 30 * time.Second}) {
		t.Fatal(timing)
	}
	for _, won := range []bool{false, true} {
		a := AllianceScore{WonAuto: won}
		cases := []struct {
			at   time.Duration
			want Shift
			ok   bool
		}{{-1, 0, false}, {0, ShiftAuto, true}, {23*time.Second - 1, ShiftAuto, true}, {23 * time.Second, ShiftTransition, true}, {36*time.Second - 1, ShiftTransition, true}, {36 * time.Second, Shift1, true}, {163*time.Second - 1, ShiftEndgame, true}, {163 * time.Second, ShiftPostMatch, true}, {166*time.Second - 1, ShiftPostMatch, true}, {166 * time.Second, 0, false}}
		for s := Shift1; s <= Shift4; s++ {
			end := (33 + 25*time.Duration(s-Shift1+1)) * time.Second
			next := s + 1
			grace := time.Duration(0)
			if a.ShiftActive(s) {
				grace = ScoringGrace
			}
			cases = append(cases, struct {
				at   time.Duration
				want Shift
				ok   bool
			}{end + grace - 1, s, true}, struct {
				at   time.Duration
				want Shift
				ok   bool
			}{end + grace, next, true})
		}
		for _, c := range cases {
			got, ok := a.ShiftAt(c.at, timing)
			if got != c.want || ok != c.ok {
				t.Errorf("won=%v at=%v got %v,%v want %v,%v", won, c.at, got, ok, c.want, c.ok)
			}
		}
	}
	// A longer pause verifies that the auto grace does not extend through the pause.
	timing.Pause = 10 * time.Second
	a := AllianceScore{}
	if s, _ := a.ShiftAt(24*time.Second, timing); s != ShiftTransition {
		t.Fatal(s)
	}
}
func TestSummary(t *testing.T) {
	th := DefaultThresholds()
	if th != (Thresholds{100, 360, 50}) {
		t.Fatal(th)
	}
	for _, c := range []struct {
		fuel             int
		goal, rp         int
		energized, super bool
	}{{99, 100, 1, false, false}, {100, 360, 2, true, false}, {359, 360, 2, true, false}, {360, 360, 3, true, true}} {
		a := AllianceScore{AutoTower: [3]TowerLevel{TowerLevel1, TowerLevel2, TowerLevel3}, EndgameTower: [3]TowerLevel{TowerLevel1, TowerLevel2, TowerLevel3}}
		a.FuelSensor[ShiftAuto] = c.fuel
		s := Summarize(&a, th, season.SideInput{})
		if s.AutoTowerPoints != 30 || s.TeleopTowerPoints != 60 || s.MatchPoints != c.fuel+90 || s.NumFuel != c.fuel || s.FuelGoal != c.goal || s.BonusRP != c.rp || s.Energized != c.energized || s.Supercharged != c.super || !s.Traversal {
			t.Fatal(s)
		}
		s = Summarize(&a, th, season.SideInput{NoBonusRP: true})
		if s.BonusRP != 0 || s.Energized || s.Supercharged || s.Traversal {
			t.Fatal(s)
		}
		if got := Summarize(&a, th, season.SideInput{Disqualified: true}); got != (Summary{}) {
			t.Fatal(got)
		}
	}
	a, b := AllianceScore{}, AllianceScore{}
	a.FuelSensor[Shift1] = 100
	a.FuelSensor[Shift2] = 500
	a.FuelSensor[ShiftPostMatch] = 4
	s := Summarize(&a, th, season.SideInput{})
	if s.TeleopFuelPoints != 104 {
		t.Fatal(s)
	}
	th.Traversal = 0
	if WinRP(th) != 2 || Summarize(&a, th, season.SideInput{}).Traversal {
		t.Fatal(th)
	}
	for _, tie := range []bool{false, true} {
		if DecideAutoWinner(&b, &b, tie) != tie {
			t.Fatal(tie)
		}
	}
	a.FuelSensor[ShiftAuto] = 1
	if !DecideAutoWinner(&a, &b, false) || DecideAutoWinner(&b, &a, true) || GameData(true) != "R" || GameData(false) != "B" {
		t.Fatal("auto winner")
	}
}

func command(name string, alliance season.Alliance, args string) season.Command {
	return season.Command{Name: name, Alliance: alliance, Args: json.RawMessage(args), Timeline: Game{}.DefaultTimeline()}
}

func TestCommands(t *testing.T) {
	game := Game{}
	score, err := game.NewScore(game.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, good := range []season.Command{
		command("set_tower", season.Red, `{"endgame":true,"robot":2,"level":"Level3"}`),
		command("adjust_fuel", season.Red, `{"shift":0,"delta":7}`),
		command("fuel_sensor", season.Blue, `{"total":4}`),
	} {
		if err := score.Apply(good); err != nil {
			t.Fatal(good.Name, err)
		}
	}
	evaluation := score.Evaluate(season.SideInput{}, season.SideInput{})
	if evaluation.Red.MatchPoints != 37 || evaluation.Blue.MatchPoints != 4 || evaluation.WinRP != 3 || evaluation.TieRP != 1 {
		t.Fatalf("%+v", evaluation)
	}
	if want := []int{37, 7, 30}; !reflect.DeepEqual(evaluation.Red.RankingValues, want) {
		t.Fatal(evaluation.Red.RankingValues)
	}
	for _, bad := range []season.Command{
		command("adjust_fuel", "green", `{"shift":0,"delta":1}`),
		command("adjust_fuel", season.Red, `{"shift":8,"delta":1}`),
		command("set_tower", season.Red, `{"robot":0,"level":"Level9"}`),
		command("set_tower", season.Red, `{"robot":3,"level":"Level1"}`),
		command("set_tower", season.Red, `not json`),
		command("nope", season.Red, `{}`),
		{Name: "adjust_fuel", Alliance: season.Red},
	} {
		if err := score.Apply(bad); !errors.Is(err, season.ErrInvalid) {
			t.Errorf("%s %s: %v", bad.Name, bad.Args, err)
		}
	}

	// Stored and read back, it scores the same.
	data, err := json.Marshal(score)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := game.LoadScore(game.DefaultOptions(), data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.Evaluate(season.SideInput{}, season.SideInput{}), evaluation) {
		t.Fatal("stored score reads differently")
	}
	if _, err := game.LoadScore(game.DefaultOptions(), json.RawMessage(`[]`)); !errors.Is(err, season.ErrInvalid) {
		t.Fatal(err)
	}
	if data := score.BeginTeleop(false); data != "R" {
		t.Fatal(data)
	}
}

func TestOptionsAndClock(t *testing.T) {
	game := Game{}
	if err := game.CheckOptions(json.RawMessage(`{"energized":-1}`)); err == nil {
		t.Fatal("accepted a negative goal")
	}
	if err := game.CheckOptions(json.RawMessage(`nope`)); err == nil {
		t.Fatal("accepted bad options")
	}
	score, err := game.NewScore(json.RawMessage(`{"traversal":0}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := score.Evaluate(season.SideInput{}, season.SideInput{}).WinRP; got != 2 {
		t.Fatal(got)
	}
	timeline := game.DefaultTimeline()
	if got := timeline.Total(); got != 163*time.Second {
		t.Fatal(got)
	}
	if TimingOf(timeline) != DefaultTiming() {
		t.Fatal(TimingOf(timeline))
	}
	if err := game.CheckTimeline(timeline); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []map[string]int{{"auto": 0}, {"endgame": 0}, {"shift_1": 0}, {"shift_3": 30}} {
		if game.CheckTimeline(timeline.WithSeconds(bad)) == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if err := game.CheckTimeline(timeline.WithSeconds(map[string]int{"pause": 0})); err != nil {
		t.Error(err)
	}
	if effect := (game).RuleEffect("G206"); !effect.NoBonusRP || !effect.NoMinorFoulPoints {
		t.Error(effect)
	}
	if effect := (game).RuleEffect("G401"); effect != (season.RuleEffect{}) {
		t.Error(effect)
	}
}

func TestBreakdown(t *testing.T) {
	data, err := os.ReadFile("testdata/frc2026.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err = json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	var walk func(map[string]any, map[string]any)
	walk = func(values, definition map[string]any) {
		props := definition["properties"].(map[string]any)
		if len(values) != len(props) {
			t.Errorf("key count %d != %d", len(values), len(props))
		}
		for k, v := range values {
			d, ok := props[k]
			if !ok {
				t.Errorf("undefined %s", k)
				continue
			}
			if nested, ok := v.(map[string]any); ok {
				walk(nested, d.(map[string]any))
			}
		}
		for k := range props {
			if _, ok := values[k]; !ok {
				t.Errorf("missing %s", k)
			}
		}
	}
	score := &MatchScore{thresholds: DefaultThresholds()}
	score.Red = AllianceScore{AutoTower: [3]TowerLevel{TowerLevel1}, EndgameTower: [3]TowerLevel{TowerLevel3}}
	for s := ShiftAuto; s < ShiftCount; s++ {
		score.Red.FuelSensor[s] = int(s) + 1
	}
	totals := season.Totals{Score: 99, FoulPoints: 15, MinorFouls: 1, MajorFouls: 1, RankingPoints: 2, NoBonusRP: true}
	for _, dq := range []bool{false, true} {
		totals.Disqualified = dq
		m := score.Breakdown(season.Red, totals, true)
		walk(m, schema["scoreBreakdown"].(map[string]any))
		if m["totalPoints"] != 99 || m["autoTowerRobot2"] != "None" || m["minorFoulCount"] != 1 || m["majorFoulCount"] != 1 || m["g206Penalty"] != true || m["rp"] != 2 {
			t.Fatal(m)
		}
		if _, err := json.Marshal(m); err != nil {
			t.Fatal(err)
		}
		if _, ok := score.Breakdown(season.Red, totals, false)["rp"]; ok {
			t.Fatal("unexpected rp")
		}
	}
}

func TestCountFuelFollowsTheClock(t *testing.T) {
	timing := DefaultTiming()
	a := AllianceScore{}
	a.CountFuel(true, 1, 0, timing)
	a.CountFuel(true, -1, 0, timing)
	a.CountFuel(true, -1, 0, timing)
	if a.FuelCount(ShiftAuto) != 0 || a.FuelAdjust[ShiftAuto] != 0 {
		t.Fatalf("auto went below zero: %+v", a.FuelAdjust)
	}
	a.CountFuel(false, 1, 5*time.Second, timing)  // Still auto on the clock: the first teleop shift.
	a.CountFuel(false, 1, 40*time.Second, timing) // Shift 1.
	a.CountFuel(false, 1, time.Hour, timing)      // After the match: the endgame.
	if a.FuelAdjust[ShiftTransition] != 1 || a.FuelAdjust[Shift1] != 1 || a.FuelAdjust[ShiftEndgame] != 1 {
		t.Fatalf("taps filed as %+v", a.FuelAdjust)
	}
	for range 4 {
		a.CountFuel(false, -1, time.Hour, timing)
	}
	if a.TeleopActiveFuel() != 0 || a.FuelAdjust != ([ShiftCount]int{}) {
		t.Errorf("after taking all back: %+v", a.FuelAdjust)
	}
}

func TestCountFuelCommandTakesOnlyOneAtATime(t *testing.T) {
	score, err := Game{}.NewScore(Game{}.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	command := func(delta int) error {
		args, _ := json.Marshal(map[string]any{"auto": true, "delta": delta})
		return score.Apply(season.Command{Name: commandCountFuel, Alliance: season.Red, Args: args, Timeline: Game{}.DefaultTimeline()})
	}
	if err := command(1); err != nil {
		t.Fatal(err)
	}
	if err := command(5); !errors.Is(err, season.ErrInvalid) {
		t.Errorf("delta 5: %v", err)
	}
}
