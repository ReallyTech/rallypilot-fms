package frc2026

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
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
		f    Foul
		want int
	}{{Foul{}, 5}, {Foul{Rule: "G206"}, 0}, {Foul{Major: true, Rule: "G206"}, 15}} {
		if c.f.Points() != c.want {
			t.Fatal(c)
		}
	}
	for _, c := range []struct {
		fuel             int
		goal, rp         int
		energized, super bool
	}{{99, 100, 1, false, false}, {100, 360, 2, true, false}, {359, 360, 2, true, false}, {360, 360, 3, true, true}} {
		a := AllianceScore{AutoTower: [3]TowerLevel{TowerLevel1, TowerLevel2, TowerLevel3}, EndgameTower: [3]TowerLevel{TowerLevel1, TowerLevel2, TowerLevel3}}
		a.FuelSensor[ShiftAuto] = c.fuel
		b := AllianceScore{Fouls: []Foul{{}, {Major: true}, {Rule: "G206"}}}
		s := Summarize(&a, &b, th)
		if s.AutoTowerPoints != 30 || s.TeleopTowerPoints != 60 || s.FoulPoints != 20 || s.OpponentMajorFouls != 1 || s.MatchPoints != c.fuel+90 || s.Score != c.fuel+110 || s.NumFuel != c.fuel || s.FuelGoal != c.goal || s.BonusRP != c.rp || s.Energized != c.energized || s.Supercharged != c.super || !s.Traversal {
			t.Fatal(s)
		}
		a.Fouls = []Foul{{Rule: "G206"}}
		s = Summarize(&a, &b, th)
		if s.BonusRP != 0 || s.Energized || s.Supercharged || s.Traversal {
			t.Fatal(s)
		}
		a.PlayoffDQ = true
		if got := Summarize(&a, &b, th); got != (Summary{PlayoffDQ: true}) {
			t.Fatal(got)
		}
	}
	a, b := AllianceScore{}, AllianceScore{}
	a.FuelSensor[Shift1] = 100
	a.FuelSensor[Shift2] = 500
	a.FuelSensor[ShiftPostMatch] = 4
	s := Summarize(&a, &b, th)
	if s.TeleopFuelPoints != 104 {
		t.Fatal(s)
	}
	th.Traversal = 0
	if WinRP(th) != 2 || Summarize(&a, &b, th).Traversal {
		t.Fatal(th)
	}
	for _, c := range []struct {
		x, y int
		want int
	}{{2, 1, 4}, {1, 1, 3}, {0, 1, 2}} {
		if got := MatchRP(Summary{Score: c.x, BonusRP: 2}, Summary{Score: c.y}, th); got != c.want {
			t.Fatal(got)
		}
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
func TestWinner(t *testing.T) {
	for _, c := range []struct {
		a, b    Summary
		playoff bool
		winner  Winner
		reason  string
	}{
		{Summary{PlayoffDQ: true, Score: 100}, Summary{}, true, WinnerBlue, ""},
		{Summary{}, Summary{PlayoffDQ: true}, false, WinnerRed, ""},
		{Summary{Score: 1}, Summary{}, true, WinnerRed, ""},
		{Summary{}, Summary{Score: 1}, true, WinnerBlue, ""},
		{Summary{OpponentMajorFouls: 1}, Summary{AutoFuelPoints: 10}, true, WinnerRed, "major_fouls"},
		{Summary{AutoFuelPoints: 1}, Summary{TeleopTowerPoints: 10}, true, WinnerRed, "auto_fuel"},
		{Summary{AutoTowerPoints: 15}, Summary{TeleopTowerPoints: 20}, true, WinnerBlue, "tower_points"},
		{Summary{}, Summary{}, true, WinnerTie, "true_tie"},
		{Summary{PlayoffDQ: true}, Summary{PlayoffDQ: true}, false, WinnerTie, ""},
		{Summary{AutoFuelPoints: 10}, Summary{}, false, WinnerTie, ""},
	} {
		w, r := DetermineWinner(c.a, c.b, c.playoff)
		if w != c.winner || r != c.reason {
			t.Fatalf("%+v got %s %s", c, w, r)
		}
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
	a := AllianceScore{AutoTower: [3]TowerLevel{TowerLevel1}, EndgameTower: [3]TowerLevel{TowerLevel3}, Fouls: []Foul{{}, {Rule: "G206"}, {Major: true}}}
	b := AllianceScore{Fouls: []Foul{{Major: true}}}
	for s := ShiftAuto; s < ShiftCount; s++ {
		a.FuelSensor[s] = int(s) + 1
	}
	for _, dq := range []bool{false, true} {
		a.PlayoffDQ = dq
		m := Breakdown(&a, &b, DefaultThresholds(), true)
		walk(m, schema["scoreBreakdown"].(map[string]any))
		if m["totalPoints"] != Summarize(&a, &b, DefaultThresholds()).Score || m["autoTowerRobot2"] != "None" || m["minorFoulCount"] != 1 || m["majorFoulCount"] != 1 || m["g206Penalty"] != true {
			t.Fatal(m)
		}
		if _, err := json.Marshal(m); err != nil {
			t.Fatal(err)
		}
		if _, ok := Breakdown(&a, &b, DefaultThresholds(), false)["rp"]; ok {
			t.Fatal("unexpected rp")
		}
	}
}
func TestRankings(t *testing.T) {
	th := DefaultThresholds()
	for _, c := range []struct{ a, b Summary }{{Summary{BonusRP: 1}, Summary{}}, {Summary{MatchPoints: 2}, Summary{MatchPoints: 1}}, {Summary{AutoFuelPoints: 2}, Summary{AutoFuelPoints: 1}}, {Summary{TeleopTowerPoints: 2}, Summary{AutoTowerPoints: 1}}} {
		entries := []TeamMatch{{Team: 1, Own: c.a}, {Team: 2, Own: c.b}}
		r := ComputeRankings(entries, []int{2, 1, 3}, th, 1)
		if r[0].Team != 1 || r[2].Team != 3 {
			t.Fatal(r)
		}
	}
	entries := []TeamMatch{{Team: 1, Own: Summary{Score: 10, MatchPoints: 100, AutoFuelPoints: 20, TeleopTowerPoints: 30}}, {Team: 1, Disqualified: true, Own: Summary{Score: 100, BonusRP: 3}}, {Team: 2, Own: Summary{Score: 10, MatchPoints: 60}}}
	r := ComputeRankings(entries, []int{3, 1, 2}, th, 3)
	if r[0].Team != 2 || r[1].Played != 2 || r[1].Disqualifications != 1 || r[1].RankingPoints != 3 || r[1].Wins != 1 || r[1].RankingScore != 1.5 || r[1].MatchPoints != 100 || r[1].TowerPoints != 30 {
		t.Fatal(r)
	}
	if !reflect.DeepEqual(RankingValues(r[1]), map[string]float64{"average_match_points": 50, "average_auto_fuel": 10, "average_tower": 15}) {
		t.Fatal(r)
	}
	for _, v := range RankingValues(Ranking{}) {
		if v != 0 {
			t.Fatal(v)
		}
	}
	teams := []int{1, 2, 3, 4, 5, 6}
	base := ComputeRankings(nil, teams, th, 0)
	changed := false
	for seed := int64(0); seed < 30; seed++ {
		got := ComputeRankings(nil, teams, th, seed)
		if !reflect.DeepEqual(got, base) {
			changed = true
		}
		reverse := []int{6, 5, 4, 3, 2, 1}
		if !reflect.DeepEqual(got, ComputeRankings(nil, reverse, th, seed)) {
			t.Fatal("unstable order")
		}
		for i, v := range got {
			if v.Rank != i+1 {
				t.Fatal(got)
			}
		}
	}
	if !changed {
		t.Fatal("seed never changes order")
	}
	reversed := []TeamMatch{entries[2], entries[1], entries[0]}
	if !reflect.DeepEqual(r, ComputeRankings(reversed, []int{2, 3, 1}, th, 3)) {
		t.Fatal("input order changed ranking")
	}
	r = ComputeRankings([]TeamMatch{{Team: 1}, {Team: 1, Opponent: Summary{Score: 1}}}, []int{1}, th, 0)
	if r[0].Ties != 1 || r[0].Losses != 1 {
		t.Fatal(r)
	}
}
