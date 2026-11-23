package scoreboard_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/publish"
	"github.com/penguin04172/rallypilot-fms/internal/publish/scoreboard"
	"github.com/penguin04172/rallypilot-fms/internal/publish/scoreboard/scoreboardsim"
)

func realisticDocument() publish.Document {
	red, blue := 120, 80
	return publish.Document{Event: publish.EventInfo{SeasonID: "frc2026"}, Content: publish.Content{
		Teams: []publish.Team{
			{Number: 1001, Name: "A"}, {Number: 1002, Name: "B"}, {Number: 1003, Name: "C"}, {Number: 1004, Name: "D"},
		},
		Matches: []publish.Match{{
			Key:    "qm1",
			Status: "completed",
			Winner: "red",
			Alliances: publish.MatchAlliances{
				Red:  publish.MatchAlliance{Teams: []int{1001, 1002}, Score: &red},
				Blue: publish.MatchAlliance{Teams: []int{1003, 1004}, Score: &blue},
			},
			ScoreBreakdown: &publish.Breakdown{
				Red:  map[string]any{"totalPoints": 120},
				Blue: map[string]any{"totalPoints": 80},
			},
		}},
		Rankings: []publish.Ranking{{
			Team: 1001, Rank: 1,
			Values: map[string]float64{"average_match_points": 120, "average_auto_fuel": 30, "average_tower": 20},
		}},
		Awards: []publish.Award{{Key: "winner", Name: "Winner", Team: 1001}},
	}}
}

func TestSignatureVector(t *testing.T) {
	expected := "v1\nPOST\n/api/fms/v1/events/2026test/sync?dryRun=true\n1762750000\n44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	if actual := scoreboard.StringToSign("POST", "/api/fms/v1/events/2026test/sync?dryRun=true", "1762750000", []byte("{}")); actual != expected {
		t.Fatalf("string to sign: %q", actual)
	}
	// This literal was independently calculated with the platform SHA256 and HMAC primitives.
	if actual := scoreboard.Signature("secret", "POST", "/api/fms/v1/events/2026test/sync?dryRun=true", "1762750000", []byte("{}")); actual != "v1=869811c54ca302ac9e6dcf285ea93d2b7c23fa179c07613002053ee906337105" {
		t.Fatal(actual)
	}
}

func TestPublish(t *testing.T) {
	simulator := scoreboardsim.New(scoreboardsim.Options{EventKey: "2026test", KeyID: "fms", Secret: "secret"})
	var captured []byte
	var captureMutex sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			captureMutex.Lock()
			captured, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(captured))
			captureMutex.Unlock()
		}
		simulator.ServeHTTP(w, r)
	}))
	defer server.Close()
	target := scoreboard.New("test", server.Client())(publish.Settings{Scoreboard: publish.ScoreboardSettings{BaseURL: server.URL, EventKey: "2026test", KeyID: "fms", Secret: "secret"}})
	ctx := context.Background()
	document := realisticDocument()
	if _, err := target.Test(ctx, document); err != nil {
		t.Fatal(err)
	}
	if simulator.Syncs() != 0 {
		t.Fatal("dry run saved data")
	}
	first, err := target.Publish(ctx, document, publish.Attempt{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := target.Publish(ctx, document, publish.Attempt{LastRevision: first.Revision})
	if err != nil || second.Revision <= first.Revision {
		t.Fatalf("revision: %+v %v", second, err)
	}
	simulator.SetFailure(409, "stale-revision")
	third, err := target.Publish(ctx, document, publish.Attempt{})
	if err != nil || third.Revision <= second.Revision {
		t.Fatalf("retry: %+v %v", third, err)
	}
	for _, test := range []struct {
		status int
		code   string
		stop   bool
	}{{401, "unauthorized", true}, {422, "validation-failed", true}, {503, "unavailable", false}} {
		simulator.SetFailure(test.status, test.code)
		_, err := target.Publish(ctx, document, publish.Attempt{})
		if err == nil || publish.IsStop(err) != test.stop {
			t.Fatalf("status %d: %v", test.status, err)
		}
	}
	document.Event.SeasonID = "generic"
	if _, err := target.Test(ctx, document); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("season mismatch: %v", err)
	}
	var fields map[string]json.RawMessage
	captureMutex.Lock()
	_ = json.Unmarshal(captured, &fields)
	captureMutex.Unlock()
	schemaData, err := os.ReadFile("testdata/sync.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required []string `json:"required"`
		Then     struct {
			Required []string `json:"required"`
		} `json:"then"`
	}
	if err := json.Unmarshal(schemaData, &schema); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(schema.Required, schema.Then.Required...) {
		if _, ok := fields[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
	server.Close()
	_, err = target.Publish(ctx, document, publish.Attempt{})
	if err == nil || publish.IsStop(err) {
		t.Fatalf("closed connection: %v", err)
	}
}
