package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/penguin04172/rallypilot-fms/internal/broadcast"
	"github.com/penguin04172/rallypilot-fms/internal/displays"
)

func dialDisplay(ctx context.Context, t *testing.T, h *harness, query string) *websocket.Conn {
	t.Helper()
	socket, _, err := websocket.Dial(ctx, strings.Replace(h.url, "http", "ws", 1)+"/api/v1/displays/connect?"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { socket.CloseNow() })
	return socket
}

func readDisplayMessage(ctx context.Context, t *testing.T, socket *websocket.Conn) map[string]any {
	t.Helper()
	_, data, err := socket.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var message map[string]any
	if err := json.Unmarshal(data, &message); err != nil {
		t.Fatal(err)
	}
	return message
}

func TestDisplayAssignAndConfigPush(t *testing.T) {
	h := newHarness(t)
	client := h.login(t, "root")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket := dialDisplay(ctx, t, h, "code=ABCD")
	readDisplayMessage(ctx, t, socket)

	const assign = `{"code":"ABCD","display":{"id":"pit-1","type":"audience","params":{}}}`
	if status, body := h.do(t, client, http.MethodPost, "/api/v1/displays/assign", assign); status != http.StatusOK {
		t.Fatalf("assign %d %s", status, body)
	}
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "pair" {
		t.Fatalf("pair %+v", message)
	}
	const update = `{"id":"pit-1","type":"wall","params":{}}`
	if status, body := h.do(t, client, http.MethodPut, "/api/v1/displays/pit-1", update); status != http.StatusOK {
		t.Fatalf("update %d %s", status, body)
	}
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "config" {
		t.Fatalf("config %+v", message)
	}
	if status, _ := h.do(t, client, http.MethodPost, "/api/v1/displays/pit-1/identify", ""); status != http.StatusNoContent {
		t.Fatalf("identify %d", status)
	}
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "identify" {
		t.Fatalf("identify %+v", message)
	}
	if status, _ := h.do(t, http.DefaultClient, http.MethodGet, "/api/v1/displays", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous list %d", status)
	}
	const unknown = `{"code":"ZZZZ","display":{"id":"pit-2","type":"wall"}}`
	if status, _ := h.do(t, client, http.MethodPost, "/api/v1/displays/assign", unknown); status != http.StatusUnprocessableEntity {
		t.Fatalf("assign to nobody %d", status)
	}
}

func TestDisplayURLHealing(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dialDisplay(ctx, t, h, "id=obs-1&type=audience&background=00ff00")
	client := h.login(t, "root")
	status, body := h.do(t, client, http.MethodGet, "/api/v1/displays", "")
	if status != http.StatusOK || !strings.Contains(body, "obs-1") {
		t.Fatalf("healing %d %s", status, body)
	}
	if status, _ := h.do(t, client, http.MethodPost, "/api/v1/displays", `{"id":"BAD","type":"wall","params":{}}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("validation %d", status)
	}
}

func TestUnknownDisplayNameCanStillPair(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket := dialDisplay(ctx, t, h, "id=pit-9&code=PQRS")
	readDisplayMessage(ctx, t, socket)
	client := h.login(t, "root")
	const assign = `{"code":"PQRS","display":{"id":"pit-9","type":"rankings"}}`
	if status, body := h.do(t, client, http.MethodPost, "/api/v1/displays/assign", assign); status != http.StatusOK {
		t.Fatalf("assign %d %s", status, body)
	}
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "pair" {
		t.Fatalf("pair %+v", message)
	}
}

func TestBadDisplayConnectionsRefused(t *testing.T) {
	h := newHarness(t)
	for _, query := range []string{"type=nope", "id=../bad&type=wall", "type=wall&background=url(x)", "code=lower", "type=wall&unknown=1"} {
		status, _ := h.do(t, http.DefaultClient, http.MethodGet, "/api/v1/displays/connect?"+query, "")
		if status != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d", query, status)
		}
	}
}

func TestDisplayPermissions(t *testing.T) {
	h := newHarness(t)
	referee := h.login(t, "referee")
	if status, _ := h.do(t, referee, http.MethodPost, "/api/v1/displays", `{"id":"pit-1","type":"audience","params":{}}`); status != http.StatusForbidden {
		t.Fatalf("referee mutation: %d", status)
	}
}

func TestStaticFilesStayInsideTheirDirectory(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	h.server.StaticDir = filepath.Join(root, "static")
	if status, _ := h.do(t, http.DefaultClient, http.MethodGet, "/api/v1/static/sponsors", ""); status != http.StatusOK {
		t.Fatalf("missing directory: %d", status)
	}
	if status, _ := h.do(t, http.DefaultClient, http.MethodGet, "/static/audio/a.wav", ""); status != http.StatusNotFound {
		t.Fatalf("missing directory file: %d", status)
	}

	sponsors := filepath.Join(h.server.StaticDir, "sponsors")
	if err := os.MkdirAll(sponsors, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(root, "secret.txt"):    "secret",
		filepath.Join(sponsors, "acme.png"):  "image",
		filepath.Join(sponsors, "notes.txt"): "notes",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	status, body := h.do(t, http.DefaultClient, http.MethodGet, "/static/sponsors/acme.png", "")
	if status != http.StatusOK || body != "image" {
		t.Errorf("file: %d %q", status, body)
	}
	for _, path := range []string{"/static/", "/static/sponsors/", "/static/" + url.PathEscape("../secret.txt"), "/static/..%2fsecret.txt"} {
		if status, body := h.do(t, http.DefaultClient, http.MethodGet, path, ""); status != http.StatusNotFound || strings.Contains(body, "secret") {
			t.Errorf("%s: %d %q", path, status, body)
		}
	}
	_, listing := h.do(t, http.DefaultClient, http.MethodGet, "/api/v1/static/sponsors", "")
	if !strings.Contains(listing, "acme.png") || strings.Contains(listing, "notes.txt") {
		t.Errorf("sponsors = %s", listing)
	}
}

func TestAudienceRulesAreSavedAndChecked(t *testing.T) {
	h := newHarness(t)
	client := h.login(t, "root")
	status, body := h.do(t, client, http.MethodGet, "/api/v1/displays/audience-rules", "")
	if status != http.StatusOK || !strings.Contains(body, `"afterBreak":"preview"`) {
		t.Fatalf("defaults %d %s", status, body)
	}
	const rules = `{"onMatchStart":true,"onMatchEnd":false,"onResultPost":true,"onPlannedBreak":true,` +
		`"onMatchLoad":true,"afterBreak":"logo","scoreDwellSeconds":5,"resultHoldSeconds":20}`
	if status, body := h.do(t, client, http.MethodPut, "/api/v1/displays/audience-rules", rules); status != http.StatusOK {
		t.Fatalf("save %d %s", status, body)
	}
	stored, err := h.server.AudienceRules.Load(context.Background())
	if err != nil || stored.OnMatchEnd || !stored.OnMatchLoad || stored.ResultHoldSeconds != 20 {
		t.Fatalf("stored %+v %v", stored, err)
	}
	if got := h.server.Presentation.AutoSwitch(); got != stored {
		t.Fatalf("in use %+v, stored %+v", got, stored)
	}
	if status, _ := h.do(t, client, http.MethodPut, "/api/v1/displays/audience-rules", `{"afterBreak":"match"}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("bad screen after break: %d", status)
	}
	referee := h.login(t, "referee")
	if status, _ := h.do(t, referee, http.MethodPut, "/api/v1/displays/audience-rules", rules); status != http.StatusForbidden {
		t.Fatalf("referee save: %d", status)
	}
}

func TestDisplayTopicSnapshotsAndTypeChange(t *testing.T) {
	harness := newHarness(t)
	hub := broadcast.NewHub()
	for _, topic := range displays.DisplayTopics["audience"] {
		if topic == "playSound" {
			hub.AddEvent(topic)
			continue
		}
		hub.AddState(topic, func(ctx context.Context) (any, error) { return nil, nil })
	}
	harness.server.Broadcast = &displays.Broadcast{Hub: hub}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket := dialDisplay(ctx, t, harness, "id=audience-test&type=audience")
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "config" {
		t.Fatalf("first: %+v", message)
	}
	for _, topic := range displays.DisplayTopics["audience"][:7] {
		if message := readDisplayMessage(ctx, t, socket); message["type"] != string(topic) {
			t.Fatalf("expected %s: %+v", topic, message)
		}
	}
	client := harness.login(t, "root")
	harness.wantStatus(t, client, http.MethodPut, "/api/v1/displays/audience-test", `{"id":"audience-test","type":"lower_third","params":{}}`, http.StatusOK)
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "config" {
		t.Fatalf("config: %+v", message)
	}
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "lowerThird" {
		t.Fatalf("caption: %+v", message)
	}
}

func TestUnpairedDisplayHasNoTopics(t *testing.T) {
	harness := newHarness(t)
	hub := broadcast.NewHub()
	hub.AddEvent("playSound")
	hub.AddState("matchLoad", func(ctx context.Context) (any, error) { return "loaded", nil })
	harness.server.Broadcast = &displays.Broadcast{Hub: hub}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket := dialDisplay(ctx, t, harness, "code=ABCD")
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "config" {
		t.Fatalf("config: %+v", message)
	}
	hub.Emit("playSound", "auto")
	harness.server.displayHub.Send("", displays.Message{Type: displays.MessageIdentify})
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "identify" {
		t.Fatalf("unexpected topic: %+v", message)
	}
}

func TestDisplayScoreRevealAndReviewPrivacy(t *testing.T) {
	harness := newMatchHarness(t, true)
	admin := harness.login(t, "root")
	keeper := harness.login(t, "keeper")
	harness.wantStatus(t, admin, http.MethodPost, "/api/v1/teams", `{"teams":[{"number":1,"name":"A"},{"number":2,"name":"B"},{"number":3,"name":"C"},{"number":4,"name":"D"},{"number":5,"name":"E"},{"number":6,"name":"F"}]}`, http.StatusOK)
	harness.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/generate", `{"type":"qualification","matchesPerTeam":1,"seed":1}`, http.StatusOK)
	harness.wantStatus(t, admin, http.MethodPost, "/api/v1/setup/activation", `{"type":"qualification"}`, http.StatusOK)
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{"key":"qm1"}`, http.StatusOK)
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	harness.waitMatchStage(t, "review")
	time.Sleep(200 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket := dialDisplay(ctx, t, harness, "id=review-screen&type=audience")
	readDisplayMessage(ctx, t, socket)
	for i := 0; i < 7; i++ {
		message := readDisplayMessage(ctx, t, socket)
		if message["type"] != "matchLoad" {
			continue
		}
		// Every station carries the team's full public record.
		stations := message["data"].(map[string]any)["stations"].([]any)
		for _, station := range stations {
			team, hasRecord := station.(map[string]any)["team"].(map[string]any)
			if !hasRecord || team["name"] == "" || team["number"] == nil {
				t.Fatalf("station without team record: %+v", station)
			}
		}
	}
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/score", `{"command":"adjust_fuel","alliance":"red","args":{"shift":6,"delta":12}}`, http.StatusOK)
	time.Sleep(200 * time.Millisecond)
	harness.server.displayHub.Send("review-screen", displays.Message{Type: displays.MessageIdentify})
	for {
		message := readDisplayMessage(ctx, t, socket)
		if message["type"] == "realtimeScore" {
			t.Fatal("review score reached audience")
		}
		if message["type"] == "identify" {
			break
		}
	}
	harness.wantStatus(t, harness.login(t, "headref"), http.MethodPost, "/api/v1/match/confirm", "", http.StatusOK)
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusOK)
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/post", "", http.StatusOK)
	for {
		if message := readDisplayMessage(ctx, t, socket); message["type"] == "scorePosted" {
			break
		}
	}
}

func TestDisplayWatchTopicsWithoutRegistration(t *testing.T) {
	harness := newHarness(t)
	hub := broadcast.NewHub()
	hub.AddState(displays.TopicLowerThird, func(ctx context.Context) (any, error) {
		return map[string]any{"visible": true, "title": "Preview"}, nil
	})
	harness.server.Broadcast = &displays.Broadcast{Hub: hub}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, strings.Replace(harness.url, "http", "ws", 1)+"/api/v1/displays/watch?type=lower_third", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	heartbeat := readDisplayMessage(ctx, t, socket)
	if heartbeat["type"] != "heartbeat" || heartbeat["serverTimeMs"].(float64) < float64(time.Now().Add(-time.Second).UnixMilli()) {
		t.Fatalf("heartbeat: %+v", heartbeat)
	}
	frame := readDisplayMessage(ctx, t, socket)
	if frame["type"] != "lowerThird" || frame["data"].(map[string]any)["title"] != "Preview" {
		t.Fatalf("topic: %+v", frame)
	}
	if len(harness.server.displayHub.ByDevice()) != 0 {
		t.Fatal("preview registered as a display")
	}
	client := harness.login(t, "root")
	status, body := harness.do(t, client, http.MethodGet, "/api/v1/displays", "")
	if status != http.StatusOK || strings.Contains(body, "Preview") {
		t.Fatalf("list: %d %s", status, body)
	}
	for _, displayType := range []string{"", "invalid"} {
		status, _ := harness.do(t, http.DefaultClient, http.MethodGet, "/api/v1/displays/watch?type="+displayType, "")
		if status != http.StatusBadRequest {
			t.Fatalf("invalid type status: %d", status)
		}
	}
}

func TestDisplayConfigHasCurrentServerTime(t *testing.T) {
	harness := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket := dialDisplay(ctx, t, harness, "type=wall")
	message := readDisplayMessage(ctx, t, socket)
	serverTime, present := message["serverTimeMs"].(float64)
	if !present || serverTime < float64(time.Now().Add(-time.Second).UnixMilli()) {
		t.Fatalf("config time: %+v", message)
	}
}
