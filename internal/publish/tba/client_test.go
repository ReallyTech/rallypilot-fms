package tba_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
	"github.com/penguin04172/rallypilot-fms/internal/publish/tba"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/tbasim"
)

func TestPublishMemoryAndFailures(t *testing.T) {
	simulator := tbasim.New(tbasim.Options{EventCode: "2026test", AuthID: "id", AuthSecret: "secret"})
	server := httptest.NewServer(simulator)
	defer server.Close()
	target := tba.New(server.URL, server.Client())(publish.Settings{TBA: publish.TBASettings{EventCode: "2026TEST", AuthID: "id", AuthSecret: "secret"}})
	doc := publish.Document{Content: publish.Content{Teams: []publish.Team{{Number: 254}}, Matches: []publish.Match{{Key: "qm12"}}}}
	changes := publish.Changes{event.SectionTeams: true, event.SectionMatches: true, event.SectionAwards: true}
	outcome, err := target.Publish(context.Background(), doc, publish.Attempt{Changes: changes})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(simulator.Calls(), []string{"team_list/update", "matches/update", "awards/update"}) {
		t.Fatal(simulator.Calls())
	}
	if string(simulator.Body("team_list/update")) != `["frc254"]` {
		t.Fatal(string(simulator.Body("team_list/update")))
	}
	var matches []map[string]any
	if err := json.Unmarshal(simulator.Body("matches/update"), &matches); err != nil {
		t.Fatal(err)
	}
	if matches[0]["score_breakdown"] != nil {
		t.Fatal(matches)
	}
	doc.Content.Matches = nil
	_, err = target.Publish(context.Background(), doc, publish.Attempt{Changes: publish.Changes{event.SectionMatches: true}, Memory: outcome.Memory})
	if err != nil {
		t.Fatal(err)
	}
	if string(simulator.Body("matches/delete")) != `["qm12"]` {
		t.Fatal("missing deletion")
	}
	for _, status := range []int{401, 500} {
		simulator.SetFailure(status)
		_, err := target.Publish(context.Background(), doc, publish.Attempt{Changes: changes})
		if err == nil || publish.IsStop(err) != (status == 401) {
			t.Fatalf("status %d: %v", status, err)
		}
	}
}

func TestSignatureVector(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-TBA-Auth-Sig"); got != "d7c1bd0c94c4695098f0451823afb9a4" {
			t.Errorf("signature = %s", got)
		}
		if r.Header.Get("User-Agent") != "RallyPilot-FMS" {
			t.Error("missing user agent")
		}
	}))
	defer server.Close()
	target := tba.New(server.URL, server.Client())(publish.Settings{TBA: publish.TBASettings{EventCode: "2026test", AuthSecret: "secret"}})
	_, err := target.Publish(context.Background(), publish.Document{Content: publish.Content{Teams: []publish.Team{{Number: 254}}}}, publish.Attempt{Changes: publish.Changes{event.SectionTeams: true}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAllSections(t *testing.T) {
	simulator := tbasim.New(tbasim.Options{EventCode: "2026test"})
	server := httptest.NewServer(simulator)
	defer server.Close()
	target := tba.New(server.URL, server.Client())(publish.Settings{TBA: publish.TBASettings{EventCode: "2026test"}})
	playoffType, score := 10, 100
	doc := publish.Document{Event: publish.EventInfo{TBAPlayoffType: &playoffType, RankingColumns: []season.RankingColumn{{Key: "match", Short: "Match"}, {Key: "auto", Short: "Auto Fuel"}, {Key: "tower", Short: "Tower"}}}, Content: publish.Content{Teams: []publish.Team{{Number: 254}}, Matches: []publish.Match{{Key: "sf7m1", Status: publish.StatusCompleted, Alliances: publish.MatchAlliances{Red: publish.MatchAlliance{Teams: []int{254}, Score: &score}}, ScoreBreakdown: &publish.Breakdown{Red: map[string]any{"totalPoints": 100}, Blue: map[string]any{}}}, {Key: "qm12"}}, Rankings: []publish.Ranking{{Team: 254, Rank: 1, RankingScore: 3.456, Values: map[string]float64{"match": 100}}}, Alliances: []publish.Alliance{{Seed: 1, Picks: []int{254, 1678}, Backup: 971}}}}
	changes := publish.Changes{}
	for _, section := range event.AllSections {
		changes[section] = true
	}
	if _, err := target.Publish(context.Background(), doc, publish.Attempt{Changes: changes}); err != nil {
		t.Fatal(err)
	}
	want := []string{"team_list/update", "matches/update", "rankings/update", "alliance_selections/update", "info/update", "awards/update"}
	if !reflect.DeepEqual(simulator.Calls(), want) {
		t.Fatal(simulator.Calls())
	}
	var rankings struct {
		Breakdowns []string
		Rankings   []map[string]any
	}
	if err := json.Unmarshal(simulator.Body("rankings/update"), &rankings); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rankings.Breakdowns, []string{"RP", "Match", "Auto Fuel", "Tower"}) || rankings.Rankings[0]["RP"] != 3.46 {
		t.Fatal(rankings)
	}
	if string(simulator.Body("alliance_selections/update")) != `[["frc254","frc1678","frc971"]]` {
		t.Fatal("backup missing")
	}
	before := len(simulator.Calls())
	if _, err := target.Publish(context.Background(), doc, publish.Attempt{Changes: publish.Changes{event.SectionRankings: true}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(simulator.Calls()[before:], []string{"rankings/update"}) {
		t.Fatal(simulator.Calls())
	}
	doc.Event.TBAPlayoffType = nil
	before = len(simulator.Calls())
	if _, err := target.Publish(context.Background(), doc, publish.Attempt{Changes: publish.Changes{event.SectionAlliances: true}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(simulator.Calls()[before:], []string{"alliance_selections/update"}) {
		t.Fatal(simulator.Calls())
	}
}
