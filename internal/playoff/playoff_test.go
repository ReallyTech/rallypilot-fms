package playoff

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"regexp"
	"testing"
)

func mustGenerate(t *testing.T, f Format, n int) *Bracket {
	t.Helper()
	b, e := Generate(f, n)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func mustResolve(t *testing.T, b *Bracket, r Results) *Resolution {
	t.Helper()
	v, e := b.Resolve(r)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func TestAllBrackets(t *testing.T) {
	for _, f := range []Format{FormatSingle, FormatDouble} {
		for n := 2; n <= 16; n++ {
			t.Run(fmt.Sprintf("%s/%d", f, n), func(t *testing.T) {
				b := mustGenerate(t, f, n)
				want := n - 1
				if f == FormatDouble {
					want = 2*n - 2
					if n == 2 {
						want = 1
					}
				}
				if len(b.Contests) != want {
					t.Fatalf("contests %d want %d", len(b.Contests), want)
				}
				seen, seeds := map[string]int{}, map[int]bool{}
				for _, c := range b.Contests {
					for _, s := range []Source{c.SourceA, c.SourceB} {
						if s.Kind == SourceSeed {
							if seeds[s.Seed] || s.Seed < 1 || s.Seed > n {
								t.Fatalf("seed repeated or invalid: %v", s)
							}
							seeds[s.Seed] = true
						} else {
							if seen[s.SetKey] == 0 || seen[s.SetKey] >= c.Round {
								t.Fatalf("not topological: %v", c)
							}
						}
					}
					seen[c.SetKey] = c.Round
				}
				if len(seeds) != n {
					t.Fatalf("seeds %v", seeds)
				}
				re := regexp.MustCompile(`^(ef|qf|sf|f)[1-9][0-9]*m[1-9][0-9]*$`)
				for _, k := range b.MatchKeys() {
					if !re.MatchString(k) {
						t.Fatal(k)
					}
				}
				for mode := 0; mode < 3; mode++ {
					results := Results{}
					losses := map[int]int{}
					rng := rand.New(rand.NewSource(int64(n)))
					for _, c := range b.Contests {
						r := mustResolve(t, b, results)
						var s ContestState
						for _, v := range r.Contests {
							if v.SetKey == c.SetKey {
								s = v
							}
						}
						if s.RedSeed == 0 || s.BlueSeed == 0 {
							t.Fatalf("stuck %s", c.SetKey)
						}
						if f == FormatDouble && c.Lane == LaneLower && (losses[s.RedSeed] != 1 || losses[s.BlueSeed] != 1) {
							t.Fatalf("lower losses: %v %v", s, losses)
						}
						red := s.RedSeed < s.BlueSeed
						if mode == 1 {
							red = !red
						}
						if mode == 2 {
							red = rng.Intn(2) == 0
						}
						side := SideBlue
						loser := s.RedSeed
						if red {
							side = SideRed
							loser = s.BlueSeed
						}
						for m := 1; m <= c.WinsRequired; m++ {
							results[c.SetKey] = append(results[c.SetKey], MatchOutcome{m, side})
						}
						losses[loser]++
					}
					r := mustResolve(t, b, results)
					if !r.Complete || r.ChampionSeed == 0 || r.FinalistSeed == 0 {
						t.Fatal(r)
					}
					for s := 1; s <= n; s++ {
						if s == r.ChampionSeed {
							continue
						}
						want := 1
						if f == FormatDouble && n > 2 && s != r.FinalistSeed {
							want = 2
						}
						if s == r.FinalistSeed && f == FormatDouble && n > 2 {
							if losses[s] < 1 || losses[s] > 2 {
								t.Fatal(losses)
							}
							continue
						}
						if losses[s] != want {
							t.Fatalf("seed %d losses %d want %d", s, losses[s], want)
						}
					}
				}
			})
		}
	}
}
func TestFixtures(t *testing.T) {
	for _, tc := range []struct {
		f Format
		n int
	}{{FormatSingle, 8}, {FormatDouble, 8}, {FormatDouble, 4}} {
		b := mustGenerate(t, tc.f, tc.n)
		raw, e := os.ReadFile("testdata/" + b.ID + ".json")
		if e != nil {
			t.Fatal(e)
		}
		var want Bracket
		if e = json.Unmarshal(raw, &want); e != nil {
			t.Fatal(e)
		}
		var swaps []string
		if len(b.Contests) != len(want.Contests) {
			t.Fatal("length")
		}
		for i, c := range b.Contests {
			w := want.Contests[i]
			if c.SourceA == w.SourceB && c.SourceB == w.SourceA {
				swaps = append(swaps, c.SetKey)
				c.SourceA, c.SourceB = c.SourceB, c.SourceA
			}
			if c != w {
				t.Errorf("%s[%d]: got %+v want %+v", b.ID, i, c, w)
			}
		}
		var expected []string
		if tc.n == 4 {
			expected = []string{"sf4"}
		}
		if !reflect.DeepEqual(swaps, expected) {
			t.Fatalf("swaps %v want %v", swaps, expected)
		}
	}
}
func TestTemplates(t *testing.T) {
	for _, f := range []Format{FormatSingle, FormatDouble} {
		b := mustGenerate(t, f, 16)
		ts := template(f)
		if len(b.Contests) != len(ts) {
			t.Fatal("length")
		}
		names := map[string]string{}
		for i, c := range ts {
			k := c.SetKey
			if f == FormatDouble && c.Lane != LaneFinal {
				k = fmt.Sprintf("sf%d", i+1)
			}
			names[c.SetKey] = k
		}
		for i, c := range ts {
			c.SetKey = names[c.SetKey]
			for _, s := range []*Source{&c.SourceA, &c.SourceB} {
				if s.Kind != SourceSeed {
					s.SetKey = names[s.SetKey]
				}
			}
			c.Round = b.Contests[i].Round
			if f == FormatDouble && c.Lane != LaneFinal {
				c.Label = fmt.Sprintf("M%d", i+1)
			}
			if c != b.Contests[i] {
				t.Fatal(c)
			}
		}
	}
	// These anchors independently guard the crossovers and late play order.
	b := mustGenerate(t, FormatDouble, 16)
	for i, w := range map[int][2]Source{16: {loserOf("sf13"), winnerOf("sf10")}, 17: {loserOf("sf14"), winnerOf("sf9")}, 24: {loserOf("sf23"), winnerOf("sf22")}, 25: {loserOf("sf24"), winnerOf("sf21")}, 27: {winnerOf("sf26"), winnerOf("sf25")}, 28: {loserOf("sf27"), winnerOf("sf28")}, 29: {winnerOf("sf27"), winnerOf("sf29")}} {
		c := b.Contests[i]
		if c.SourceA != w[0] || c.SourceB != w[1] {
			t.Fatalf("anchor %d: %+v", i, c)
		}
	}
}
func TestSchemaProperties(t *testing.T) {
	raw, e := os.ReadFile("testdata/playoff-definition.schema.json")
	if e != nil {
		t.Fatal(e)
	}
	var schema map[string]any
	if e = json.Unmarshal(raw, &schema); e != nil {
		t.Fatal(e)
	}
	var check func(any, map[string]any)
	check = func(value any, s map[string]any) {
		if ref, ok := s["$ref"].(string); ok {
			if ref != "#/$defs/source" {
				t.Fatal(ref)
			}
			s = schema["$defs"].(map[string]any)["source"].(map[string]any)
		}
		if choices, ok := s["oneOf"].([]any); ok {
			obj := value.(map[string]any)
			idx := 1
			if obj["kind"] == "seed" {
				idx = 0
			}
			s = choices[idx].(map[string]any)
		}
		switch v := value.(type) {
		case map[string]any:
			p := s["properties"].(map[string]any)
			for k, x := range v {
				sub, ok := p[k]
				if !ok {
					t.Fatalf("unexpected property %s", k)
				}
				check(x, sub.(map[string]any))
			}
			if req, ok := s["required"].([]any); ok {
				for _, k := range req {
					if _, ok := v[k.(string)]; !ok {
						t.Fatal("missing", k)
					}
				}
			}
		case []any:
			for _, x := range v {
				check(x, s["items"].(map[string]any))
			}
		}
	}
	for _, f := range []Format{FormatSingle, FormatDouble} {
		for n := 2; n <= 16; n++ {
			raw, e := json.Marshal(mustGenerate(t, f, n))
			if e != nil {
				t.Fatal(e)
			}
			var v any
			if e = json.Unmarshal(raw, &v); e != nil {
				t.Fatal(e)
			}
			check(v, schema)
		}
	}
}
func TestMetadata(t *testing.T) {
	for _, f := range []Format{FormatSingle, FormatDouble} {
		for n := 2; n <= 16; n++ {
			b := mustGenerate(t, f, n)
			want := -1
			if f == FormatSingle && n <= 8 {
				want = 0
			}
			if f == FormatDouble && n == 4 {
				want = 11
			}
			if f == FormatDouble && n >= 5 && n <= 8 {
				want = 10
			}
			if want < 0 {
				if b.TBAPlayoffType != nil {
					t.Fatal(b)
				}
			} else if b.TBAPlayoffType == nil || *b.TBAPlayoffType != want {
				t.Fatal(b)
			}
		}
	}
	for _, n := range []int{-1, 0, 1, 17} {
		if _, e := Generate(FormatSingle, n); e == nil {
			t.Fatal(n)
		}
	}
	if _, e := Generate("bad", 8); e == nil {
		t.Fatal("format")
	}
	b := mustGenerate(t, FormatDouble, 2)
	c := b.Contests[0]
	if c.SetKey != "f1" || c.SourceA != seedSource(1) || c.SourceB != seedSource(2) {
		t.Fatal(c)
	}
}
func TestResolution(t *testing.T) {
	b := mustGenerate(t, FormatSingle, 4)
	for name, r := range map[string]Results{
		"unknown": {"bad": nil}, "unresolved": {"f1": {{1, SideRed}}}, "zero": {"sf1": {{0, SideRed}}}, "above": {"sf1": {{4, SideRed}}}, "duplicate": {"sf1": {{1, SideTie}, {1, SideRed}}}, "winner": {"sf1": {{1, "bad"}}}, "after": {"sf1": {{1, SideRed}, {2, SideRed}, {3, SideBlue}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := b.Resolve(r); e == nil {
				t.Fatal("expected error")
			}
		})
	}
	r := mustResolve(t, b, nil)
	if !reflect.DeepEqual(r.Contests[0].VisibleMatches, []int{1, 2}) || len(r.Contests[2].VisibleMatches) != 0 {
		t.Fatal(r)
	}
	results := Results{"sf1": {{2, SideRed}, {1, SideTie}}}
	r = mustResolve(t, b, results)
	s := r.Contests[0]
	if s.Played != 2 || s.RedWins != 1 || s.Complete || !reflect.DeepEqual(s.VisibleMatches, []int{1, 2, 3}) {
		t.Fatal(s)
	}
	results["sf1"] = append(results["sf1"], MatchOutcome{3, SideRed})
	results["sf2"] = []MatchOutcome{{1, SideBlue}, {2, SideBlue}}
	r = mustResolve(t, b, results)
	if !r.Contests[0].Complete || !reflect.DeepEqual(r.Contests[0].VisibleMatches, []int{1, 2, 3}) {
		t.Fatal(r)
	}
	results["f1"] = []MatchOutcome{{1, SideTie}, {2, SideTie}, {3, SideTie}, {4, SideRed}, {5, SideBlue}, {6, SideRed}}
	r = mustResolve(t, b, results)
	if !r.Complete || r.ChampionSeed != 1 || r.FinalistSeed != 3 || r.Contests[2].Played != 6 {
		t.Fatal(r)
	}
	d := mustGenerate(t, FormatDouble, 4)
	r = mustResolve(t, d, Results{"sf1": {{1, SideTie}}})
	if r.Contests[0].Complete || !reflect.DeepEqual(r.Contests[0].VisibleMatches, []int{1}) {
		t.Fatal(r)
	}
	r = mustResolve(t, d, Results{"sf1": {{1, SideRed}}})
	if !r.Contests[0].Complete {
		t.Fatal(r)
	}
	before := mustResolve(t, b, Results{"sf1": {{1, SideRed}, {2, SideRed}}})
	same := mustResolve(t, b, Results{"sf1": {{1, SideRed}, {2, SideTie}, {3, SideRed}}})
	after := mustResolve(t, b, Results{"sf1": {{1, SideBlue}, {2, SideBlue}}})
	empty := mustResolve(t, b, nil)
	if AdvancementChanged(before, same, "sf1") || !AdvancementChanged(before, after, "sf1") || !AdvancementChanged(after, before, "sf1") || AdvancementChanged(empty, before, "sf1") || !AdvancementChanged(before, empty, "sf1") || AdvancementChanged(nil, after, "sf1") || AdvancementChanged(before, after, "absent") {
		t.Fatal("advancement")
	}
}

func TestExactSixteenPairings(t *testing.T) {
	cases := []struct {
		format Format
		pairs  [][2]string
	}{
		{FormatSingle, [][2]string{{"1", "16"}, {"8", "9"}, {"4", "13"}, {"5", "12"}, {"2", "15"}, {"7", "10"}, {"3", "14"}, {"6", "11"}, {"wef1", "wef2"}, {"wef3", "wef4"}, {"wef5", "wef6"}, {"wef7", "wef8"}, {"wqf1", "wqf2"}, {"wqf3", "wqf4"}, {"wsf1", "wsf2"}}},
		{FormatDouble, [][2]string{{"1", "16"}, {"8", "9"}, {"4", "13"}, {"5", "12"}, {"2", "15"}, {"7", "10"}, {"3", "14"}, {"6", "11"}, {"lsf1", "lsf2"}, {"lsf3", "lsf4"}, {"lsf5", "lsf6"}, {"lsf7", "lsf8"}, {"wsf1", "wsf2"}, {"wsf3", "wsf4"}, {"wsf5", "wsf6"}, {"wsf7", "wsf8"}, {"lsf13", "wsf10"}, {"lsf14", "wsf9"}, {"lsf15", "wsf12"}, {"lsf16", "wsf11"}, {"wsf17", "wsf18"}, {"wsf19", "wsf20"}, {"wsf13", "wsf14"}, {"wsf15", "wsf16"}, {"lsf23", "wsf22"}, {"lsf24", "wsf21"}, {"wsf23", "wsf24"}, {"wsf26", "wsf25"}, {"lsf27", "wsf28"}, {"wsf27", "wsf29"}}},
	}
	encode := func(s Source) string {
		if s.Kind == SourceSeed {
			return fmt.Sprint(s.Seed)
		}
		if s.Kind == SourceWinner {
			return "w" + s.SetKey
		}
		return "l" + s.SetKey
	}
	for _, tc := range cases {
		b := mustGenerate(t, tc.format, 16)
		if len(b.Contests) != len(tc.pairs) {
			t.Fatal("length")
		}
		for i, c := range b.Contests {
			if got := [2]string{encode(c.SourceA), encode(c.SourceB)}; got != tc.pairs[i] {
				t.Fatalf("%s %d: %v want %v", tc.format, i, got, tc.pairs[i])
			}
			w, m := 1, 1
			if tc.format == FormatSingle {
				w, m = 2, 3
			}
			if c.Lane == LaneFinal {
				w, m = 2, 6
			}
			if c.WinsRequired != w || c.MaxMatchNumber != m {
				t.Fatal(c)
			}
		}
	}
}
