package schedule

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func teams(n int) []int {
	a := make([]int, n)
	for i := range a {
		a[i] = i + 1
	}
	return a
}
func TestCases(t *testing.T) {
	for _, c := range [][2]int{{6, 1}, {7, 1}, {13, 7}, {24, 10}, {30, 10}, {40, 11}, {60, 12}, {100, 12}} {
		t.Run(fmt.Sprint(c), func(t *testing.T) {
			if testing.Short() && c[0] >= 24 {
				t.Skip()
			}
			start := time.Now()
			ts := teams(c[0])
			m, e := Generate(context.Background(), Options{Teams: ts, MatchesPerTeam: c[1], Seed: 42})
			if e != nil {
				t.Fatal(e)
			}
			if e = Validate(m, ts, c[1], 3); e != nil {
				t.Fatal(e)
			}
			q := Evaluate(m, ts, 3)
			if c[0] == 30 && (q.MinTurnaround < 2 || q.MaxColorImbalance > 2) {
				t.Fatal("quality target", q)
			}
			if c[0] == 60 && q.MinTurnaround < 5 {
				t.Fatal("quality target", q)
			}
			if q.SurrogateSlots != NumMatches(c[0], c[1], 3)*6-c[0]*c[1] {
				t.Fatal(q)
			}
			t.Logf("duration=%s metrics=%+v", time.Since(start), q)
		})
	}
}
func TestDeterminism(t *testing.T) {
	o := Options{Teams: teams(13), MatchesPerTeam: 7, Seed: 12, Iterations: 1000}
	a, _ := Generate(context.Background(), o)
	b, _ := Generate(context.Background(), o)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("not deterministic")
	}
	o.Seed++
	b, _ = Generate(context.Background(), o)
	if reflect.DeepEqual(a, b) {
		t.Fatal("seed ignored")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := Generate(ctx, o); e == nil {
		t.Fatal("cancellation ignored")
	}
}
func TestValidation(t *testing.T) {
	ts := teams(6)
	m, _ := Generate(context.Background(), Options{Teams: ts, MatchesPerTeam: 1, Iterations: 1})
	for _, mut := range []func([]Match){func(a []Match) { a[0].Number = 2 }, func(a []Match) { a[0].Red[0] = a[0].Red[1] }, func(a []Match) { a[0].Red[0] = 99 }, func(a []Match) { a[0].RedSurrogate[0] = true }} {
		a := append([]Match(nil), m...)
		mut(a)
		if Validate(a, ts, 1, 3) == nil {
			t.Fatal("accepted invalid schedule")
		}
	}
	for _, o := range []Options{{Teams: teams(5), MatchesPerTeam: 1}, {Teams: ts}, {Teams: []int{1, 1, 2, 3, 4, 5}, MatchesPerTeam: 1}, {Teams: []int{0, 1, 2, 3, 4, 5}, MatchesPerTeam: 1}} {
		if _, e := Generate(context.Background(), o); e == nil {
			t.Fatal("accepted invalid options")
		}
	}
	if Validate(nil, ts, 1, 3) == nil {
		t.Fatal("accepted missing matches")
	}
}
func TestMetrics(t *testing.T) {
	m := []Match{{Number: 1, Red: [3]int{1, 2, 3}, Blue: [3]int{4, 5, 6}}, {Number: 3, Red: [3]int{1, 2, 3}, Blue: [3]int{4, 5, 6}}}
	want := Metrics{MinTurnaround: 2, AvgTurnaround: 2, MaxPartnerRepeats: 1, MaxOpponentRepeats: 1, MaxColorImbalance: 2, MaxStationImbalance: 2}
	if got := Evaluate(m, teams(6), 3); got != want {
		t.Fatalf("%+v", got)
	}
}
func TestTimes(t *testing.T) {
	s := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := []Block{{s, 2, time.Minute}, {s.Add(time.Hour), 2, 2 * time.Minute}}
	a, e := AssignTimes(4, b)
	if e != nil || len(a) != 4 || !a[3].Equal(s.Add(62*time.Minute)) {
		t.Fatal(a, e)
	}
	if _, e = AssignTimes(5, b); e == nil {
		t.Fatal("capacity")
	}
	for _, bad := range [][]Block{{{s, 0, time.Minute}}, {{s, 1, 0}}, {{s, 2, time.Minute}, {s.Add(time.Minute), 1, time.Minute}}} {
		if _, e = AssignTimes(1, bad); e == nil {
			t.Fatal("invalid block")
		}
	}
}
func TestCSV(t *testing.T) {
	m, _ := Generate(context.Background(), Options{Teams: teams(7), MatchesPerTeam: 1, Iterations: 1})
	var b bytes.Buffer
	if e := WriteCSV(&b, m); e != nil {
		t.Fatal(e)
	}
	a, e := ReadCSV(&b)
	if e != nil || !reflect.DeepEqual(a, m) {
		t.Fatal(a, e)
	}
	h := strings.Join(header, ",") + "\n"
	for _, s := range []string{"wrong\n", h + "1,2\n", h + "x,1,2,3,4,5,6,0,0,0,0,0,0\n", h + "1,1,2,3,4,5,6,2,0,0,0,0,0\n"} {
		if _, e := ReadCSV(strings.NewReader(s)); e == nil || !strings.Contains(e.Error(), "Row ") {
			t.Fatal(e)
		}
	}
}

func TestSmallerAlliances(t *testing.T) {
	for _, perAlliance := range []int{1, 2} {
		ts := teams(10)
		m, e := Generate(context.Background(), Options{Teams: ts, MatchesPerTeam: 4, Seed: 3, TeamsPerAlliance: perAlliance})
		if e != nil {
			t.Fatal(e)
		}
		if e = Validate(m, ts, 4, perAlliance); e != nil {
			t.Fatal(e)
		}
		for _, match := range m {
			if match.Red[perAlliance] != 0 || match.Blue[perAlliance] != 0 {
				t.Fatalf("%d per alliance filled an extra station: %+v", perAlliance, match)
			}
		}
		q := Evaluate(m, ts, perAlliance)
		if q.MaxColorImbalance > 2 {
			t.Fatalf("%d per alliance: %+v", perAlliance, q)
		}
		// The same schedule breaks the rules of a larger alliance.
		if Validate(m, ts, 4, perAlliance+1) == nil {
			t.Fatal("accepted a schedule with too few teams on each side")
		}
	}
	// An alliance too large for the setting is refused.
	full, _ := Generate(context.Background(), Options{Teams: teams(6), MatchesPerTeam: 1, Iterations: 1})
	if Validate(full, teams(6), 1, 2) == nil {
		t.Fatal("accepted three teams where two play")
	}
	for _, o := range []Options{{Teams: teams(6), MatchesPerTeam: 1, TeamsPerAlliance: 4}, {Teams: teams(3), MatchesPerTeam: 1, TeamsPerAlliance: 2}} {
		if _, e := Generate(context.Background(), o); e == nil {
			t.Fatal("accepted invalid alliance size")
		}
	}
}

func TestSurrogateLimit(t *testing.T) {
	ts := teams(7)
	m, _ := Generate(context.Background(), Options{Teams: ts, MatchesPerTeam: 7, Iterations: 1})
	// Preserving total counts isolates the per-team surrogate limit.
	for i := range m {
		m[i].RedSurrogate = [3]bool{}
		m[i].BlueSurrogate = [3]bool{}
	}
	marked := 0
	for i := range m {
		for j, v := range m[i].Red {
			if v == 1 && marked < 2 {
				m[i].RedSurrogate[j] = true
				marked++
			}
		}
		for j, v := range m[i].Blue {
			if v == 1 && marked < 2 {
				m[i].BlueSurrogate[j] = true
				marked++
			}
		}
	}
	if Validate(m, ts, 7, 3) == nil {
		t.Fatal("accepted multiple surrogates")
	}
}

// TestTwelveTeamsAllMeet guards against the schedule where twice a match's worth
// of teams splits into two groups that play alternate matches and never meet.
func TestTwelveTeamsAllMeet(t *testing.T) {
	teams := make([]int, 12)
	for i := range teams {
		teams[i] = 1001 + i
	}
	for seed := int64(1); seed <= 3; seed++ {
		matches, err := Generate(context.Background(), Options{Teams: teams, MatchesPerTeam: 8, Seed: seed})
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(matches, teams, 8, 3); err != nil {
			t.Fatal(err)
		}
		if metrics := Evaluate(matches, teams, 3); metrics.NeverMetPairs != 0 {
			t.Errorf("seed %d: %d pairs never meet (back-to-back %d)", seed, metrics.NeverMetPairs, metrics.BackToBack)
		}
	}
}

func TestMetricsCountBackToBackAndNeverMet(t *testing.T) {
	teams := []int{1, 2, 3, 4, 5, 6, 7}
	matches := []Match{
		{Number: 1, Red: [3]int{1, 2, 3}, Blue: [3]int{4, 5, 6}},
		{Number: 2, Red: [3]int{1, 2, 3}, Blue: [3]int{4, 5, 7}},
	}
	metrics := Evaluate(matches, teams, 3)
	// Five teams play both matches in a row; 6 and 7 never share the field.
	if metrics.BackToBack != 5 || metrics.NeverMetPairs != 1 {
		t.Errorf("metrics = %+v", metrics)
	}
}
