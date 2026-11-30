package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

type fakeDS struct{}

func (fakeDS) Update(field.Frame, bool) {}

func (fakeDS) Links() (links [field.NumStations]field.Link) {
	for i := range links {
		links[i] = field.Link{DS: true, Radio: true, Rio: true, Robot: true}
	}
	return links
}

func (fakeDS) Status() field.ServiceStatus { return field.ServiceStatus{Ready: true} }

const testLoadMatch = `{"command":"load_match","match":{"type":"test","number":3,"teams":[254,1678,1114,971,118,2056]}}`

func newFieldHarness(t *testing.T) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a := arena.New(slog.New(slog.DiscardHandler), fakeDS{}, arena.NoNetwork{}, season.Timeline{
		{Name: "auto", Kind: season.PhaseAuto, Duration: time.Hour},
	})
	go func() {
		a.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	h := newHarnessWith(t, a)
	for username, role := range map[string]auth.Role{"fta": auth.RoleFTA, "headref": auth.RoleHeadRef} {
		if _, err := h.service.CreateUser(ctx, username, testPassword, role); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func command(t *testing.T, h *harness, client *http.Client, body string) (int, string) {
	t.Helper()
	return h.do(t, client, http.MethodPost, "/api/v1/field/commands", body)
}

func waitForState(t *testing.T, h *harness, want arena.State) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for h.server.Arena.Snapshot().State != want {
		if time.Now().After(deadline) {
			t.Fatalf("state = %s, want %s", h.server.Arena.Snapshot().State, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestFieldCommandsRunAMatch(t *testing.T) {
	h := newFieldHarness(t)
	fta := h.login(t, "fta")

	// Loading is all the preparation a match needs; it may start at once.
	if code, data := command(t, h, fta, testLoadMatch); code != http.StatusOK {
		t.Fatalf("load: %d %s", code, data)
	}
	waitForState(t, h, arena.StatePreStart)

	code, data := h.do(t, http.DefaultClient, http.MethodGet, "/api/v1/field/state", "")
	if code != http.StatusOK || !strings.Contains(data, `"canStart":true`) {
		t.Fatalf("state: %d %s", code, data)
	}
	if code, data := command(t, h, fta, `{"command":"start"}`); code != http.StatusOK || !strings.Contains(data, `"state":"running"`) {
		t.Fatalf("start: %d %s", code, data)
	}
	if code, data := command(t, h, fta, `{"command":"abort"}`); code != http.StatusOK || !strings.Contains(data, `"aborted":true`) {
		t.Fatalf("abort: %d %s", code, data)
	}
}

func TestFieldCommandErrors(t *testing.T) {
	h := newFieldHarness(t)
	fta := h.login(t, "fta")

	cases := []struct {
		body string
		code int
		want string
	}{
		{`{"command":"start"}`, http.StatusConflict, "blocked"},
		{`{"command":"nonsense"}`, http.StatusUnprocessableEntity, "invalid-command"},
		{`{"command":"load_match"}`, http.StatusUnprocessableEntity, "invalid-command"},
		{`{"command":"set_bypass","station":"Z9"}`, http.StatusUnprocessableEntity, "invalid-command"},
		{`{"command":"load_match","match":{"type":"bogus","number":1,"teams":[0,0,0,0,0,0]}}`, http.StatusUnprocessableEntity, "invalid-command"},
		{`{"command":"abort"}`, http.StatusConflict, "blocked"},
	}
	for _, c := range cases {
		code, data := command(t, h, fta, c.body)
		if code != c.code || !strings.Contains(data, c.want) {
			t.Errorf("%s: %d %s", c.body, code, data)
		}
	}
}

func TestFieldCommandPermissions(t *testing.T) {
	h := newFieldHarness(t)
	if code, _ := command(t, h, newClient(t), `{"command":"reset_network"}`); code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", code)
	}
	if code, _ := command(t, h, h.login(t, "referee"), `{"command":"abort"}`); code != http.StatusForbidden {
		t.Errorf("referee abort: %d", code)
	}

	headRef := h.login(t, "headref")
	if code, _ := command(t, h, headRef, `{"command":"reset_network"}`); code != http.StatusForbidden {
		t.Errorf("head referee reset network: %d", code)
	}
	// A head referee reaches the state check, so the stop itself is permitted.
	if code, _ := command(t, h, headRef, `{"command":"abort"}`); code != http.StatusConflict {
		t.Errorf("head referee abort: %d", code)
	}
}

func dialStream(t *testing.T, h *harness) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.url, "http")+"/api/v1/field/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func readStream(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var message map[string]any
	if err := json.Unmarshal(data, &message); err != nil {
		t.Fatal(err)
	}
	return message
}

func TestStreamNeedsNoLoginAndFollowsChanges(t *testing.T) {
	h := newFieldHarness(t)
	conn := dialStream(t, h)

	message := readStream(t, conn)
	if message["version"] != float64(StreamVersion) || message["type"] != "snapshot" {
		t.Fatalf("message = %v", message)
	}
	if command(t, h, h.login(t, "fta"), testLoadMatch); true {
		deadline := time.Now().Add(5 * time.Second)
		for {
			snapshot := readStream(t, conn)["snapshot"].(map[string]any)
			if snapshot["state"] == "pre_start" {
				if snapshot["matchNumber"] != float64(3) {
					t.Errorf("snapshot = %v", snapshot)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("stream never showed the loaded match")
			}
		}
	}
}

func TestStreamRefusesCrossSiteBrowsers(t *testing.T) {
	h := newFieldHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	header := http.Header{"Origin": {"https://evil.example"}}
	_, response, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.url, "http")+"/api/v1/field/stream",
		&websocket.DialOptions{HTTPHeader: header})
	if err == nil {
		t.Fatal("cross-origin subscription was accepted")
	}
	if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("response = %+v", response)
	}
}

// TestSnapshotMatchesPublishedSchema keeps the contract station clients build
// against from drifting. Every required property must be sent, and every
// property sent must be documented.
func TestSnapshotMatchesPublishedSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "api", "field-stream-v1.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Defs map[string]struct {
			Required   []string       `json:"required"`
			Properties map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}

	h := newFieldHarness(t)
	fta := h.login(t, "fta")
	command(t, h, fta, testLoadMatch)
	// A pressed station stop leaves a start condition to send.
	if err := h.server.Arena.SetStationStops(context.Background(), field.R1, true, false); err != nil {
		t.Fatal(err)
	}
	// The published snapshot catches up on the control loop's next step.
	current := h.server.Arena.Snapshot()
	for deadline := time.Now().Add(5 * time.Second); len(current.StartConditions) == 0; current = h.server.Arena.Snapshot() {
		if time.Now().After(deadline) {
			t.Fatal("expected start conditions")
		}
		time.Sleep(5 * time.Millisecond)
	}
	encoded, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		t.Fatal(err)
	}

	check := func(name string, value map[string]any) {
		t.Helper()
		def := schema.Defs[name]
		for _, key := range def.Required {
			if _, ok := value[key]; !ok {
				t.Errorf("%s lacks required %q", name, key)
			}
		}
		for key := range value {
			if _, ok := def.Properties[key]; !ok {
				t.Errorf("%s sends undocumented %q", name, key)
			}
		}
	}
	check("Snapshot", snapshot)
	stations := snapshot["stations"].([]any)
	if len(stations) != field.NumStations {
		t.Fatalf("stations = %d", len(stations))
	}
	station := stations[0].(map[string]any)
	check("Station", station)
	check("Link", station["link"].(map[string]any))
	conditions := snapshot["startConditions"].([]any)
	check("Condition", conditions[0].(map[string]any))
}

// scoreJSON returns the score part of a match state, re-encoded so two states
// can be compared whatever order their keys arrived in.
func scoreJSON(t *testing.T, state map[string]any) string {
	t.Helper()
	data, err := json.Marshal(state["score"])
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func matchScore(t *testing.T, h *harness, client *http.Client) string {
	t.Helper()
	var state map[string]any
	if err := json.Unmarshal([]byte(h.wantStatus(t, client, http.MethodGet, "/api/v1/match/state", "", http.StatusOK)), &state); err != nil {
		t.Fatal(err)
	}
	return scoreJSON(t, state)
}

// waitStreamScore reads the stream until its match score equals want.
func waitStreamScore(t *testing.T, conn *websocket.Conn, want, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		message := readStream(t, conn)
		if match, ok := message["match"].(map[string]any); ok && scoreJSON(t, match) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stream never showed the %s", what)
		}
	}
}

// TestStreamStopsShowingReviewScoreAfterLogout keeps a stream opened while
// signed in from leaking the score under review once its user has logged out.
func TestStreamStopsShowingReviewScoreAfterLogout(t *testing.T) {
	previous := streamSessionCheckPeriod
	streamSessionCheckPeriod = 50 * time.Millisecond
	t.Cleanup(func() { streamSessionCheckPeriod = previous })

	h := newMatchHarness(t)
	admin := h.login(t, "root")
	keeper := h.login(t, "keeper")
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams", `{"teams":[{"number":1,"name":"A"},{"number":2,"name":"B"},{"number":3,"name":"C"},{"number":4,"name":"D"},{"number":5,"name":"E"},{"number":6,"name":"F"}]}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/generate", `{"type":"qualification","matchesPerTeam":1,"seed":1}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/setup/activation", `{"type":"qualification"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{"key":"qm1"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	h.waitMatchStage(t, "review")
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/score", `{"command":"adjust_fuel","alliance":"red","args":{"shift":6,"delta":12}}`, http.StatusOK)

	staffScore := matchScore(t, h, keeper)
	publicScore := matchScore(t, h, newClient(t))
	if staffScore == publicScore {
		t.Fatalf("review score matches the public score: %s", staffScore)
	}

	base, err := url.Parse(h.url)
	if err != nil {
		t.Fatal(err)
	}
	header := http.Header{}
	for _, cookie := range keeper.Jar.Cookies(base) {
		header.Add("Cookie", cookie.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.url, "http")+"/api/v1/field/stream",
		&websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })

	waitStreamScore(t, conn, staffScore, "score under review")
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/auth/logout", "", http.StatusNoContent)
	waitStreamScore(t, conn, publicScore, "public score after logout")
}
