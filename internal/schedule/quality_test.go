package schedule

import (
	"context"
	"testing"
	"time"
)

// TestDefaultSearchQuality guards the default search budget. Weakening it should
// fail here rather than quietly producing worse schedules at an event.
func TestDefaultSearchQuality(t *testing.T) {
	if testing.Short() {
		t.Skip("spends the full search budget")
	}
	cases := []struct {
		teams, perTeam, minTurnaround, maxPartnerRepeats int
	}{
		{30, 10, 3, 1},
		{60, 12, 6, 1},
	}
	for _, c := range cases {
		teams := make([]int, c.teams)
		for i := range teams {
			teams[i] = i + 1
		}
		started := time.Now()
		matches, err := Generate(context.Background(), Options{Teams: teams, MatchesPerTeam: c.perTeam, Seed: 42})
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(matches, teams, c.perTeam, 3); err != nil {
			t.Fatal(err)
		}
		metrics := Evaluate(matches, teams, 3)
		t.Logf("%d teams at %d: %+v in %v", c.teams, c.perTeam, metrics, time.Since(started))
		if metrics.MinTurnaround < c.minTurnaround {
			t.Errorf("%d teams: min turnaround %d", c.teams, metrics.MinTurnaround)
		}
		if metrics.MaxPartnerRepeats > c.maxPartnerRepeats {
			t.Errorf("%d teams: partner repeats %d", c.teams, metrics.MaxPartnerRepeats)
		}
	}
}
