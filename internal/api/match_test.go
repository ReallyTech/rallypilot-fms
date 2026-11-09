package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// newMatchHarness runs a real arena and flow with a very short match.
func newMatchHarness(t *testing.T) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a := arena.New(slog.New(slog.DiscardHandler), fakeDS{}, arena.NoNetwork{}, season.Timeline{
		{Name: "auto", Kind: season.PhaseAuto, Duration: 20 * time.Millisecond},
		{Name: "teleop", Kind: season.PhaseTeleop, Duration: 20 * time.Millisecond},
	})
	h := newHarnessWith(t, a)
	done := make(chan struct{}, 2)
	go func() {
		a.Run(ctx)
		done <- struct{}{}
	}()
	go func() {
		h.server.Flow.Run(ctx)
		done <- struct{}{}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		<-done
	})
	for username, role := range map[string]auth.Role{
		"keeper": auth.RoleScorekeeper, "headref": auth.RoleHeadRef, "fta": auth.RoleFTA,
	} {
		if _, err := h.service.CreateUser(ctx, username, testPassword, role); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func (h *harness) wantStatus(t *testing.T, client *http.Client, method, path, body string, want int) string {
	t.Helper()
	code, data := h.do(t, client, method, path, body)
	if code != want {
		t.Fatalf("%s %s: %d %s", method, path, code, data)
	}
	return data
}

func (h *harness) waitMatchStage(t *testing.T, stage string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, data := h.do(t, http.DefaultClient, http.MethodGet, "/api/v1/match/state", "")
		if strings.Contains(data, `"stage":"`+stage+`"`) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stage never reached %s: %s", stage, data)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestMatchLifecycleOverHTTP(t *testing.T) {
	h := newMatchHarness(t)
	admin := h.login(t, "root")
	keeper := h.login(t, "keeper")
	headRef := h.login(t, "headref")
	referee := h.login(t, "referee")

	teams := []string{}
	for i := 1; i <= 6; i++ {
		teams = append(teams, `{"number":`+string(rune('0'+i))+`,"name":"T"}`)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams", `{"teams":[`+strings.Join(teams, ",")+`]}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/generate",
		`{"type":"qualification","matchesPerTeam":1,"seed":1}`, http.StatusOK)

	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{"key":"qm1"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"prestart"}`, http.StatusOK)
	deadline := time.Now().Add(5 * time.Second)
	for h.server.Arena.Snapshot().State != arena.StatePrestarted {
		if time.Now().After(deadline) {
			t.Fatal("prestart never finished")
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	h.waitMatchStage(t, "review")

	const adjust = `{"command":"adjust_fuel","alliance":"red","shift":6,"delta":12}`
	h.wantStatus(t, referee, http.MethodPost, "/api/v1/match/score", adjust, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusConflict)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/confirm", "", http.StatusForbidden)
	h.wantStatus(t, headRef, http.MethodPost, "/api/v1/match/confirm", "", http.StatusOK)
	h.wantStatus(t, referee, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusForbidden)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusOK)

	// Not public until posted.
	h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/matches/qm1/result", "", http.StatusNotFound)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/post", "", http.StatusOK)
	result := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/matches/qm1/result", "", http.StatusOK)
	if !strings.Contains(result, `"playNumber":1`) {
		t.Errorf("result = %s", result)
	}

	rankings := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/rankings", "", http.StatusOK)
	var parsed struct {
		Rankings []struct {
			Played int `json:"played"`
		} `json:"rankings"`
	}
	if err := json.Unmarshal([]byte(rankings), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Rankings) != 6 || parsed.Rankings[0].Played != 1 {
		t.Errorf("rankings = %s", rankings)
	}

	// Editing: comment required, history kept and public.
	var official struct {
		Score json.RawMessage `json:"score"`
	}
	if err := json.Unmarshal([]byte(result), &official); err != nil {
		t.Fatal(err)
	}
	edit := func(comment string) string {
		return `{"score":` + string(official.Score) + `,"comment":"` + comment + `"}`
	}
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/matches/qm1/edit", edit(" "), http.StatusUnprocessableEntity)
	h.wantStatus(t, referee, http.MethodPost, "/api/v1/matches/qm1/edit", edit("x"), http.StatusForbidden)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/matches/qm1/edit", edit("fixed"), http.StatusNoContent)
	edits := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/matches/qm1/edits", "", http.StatusOK)
	if !strings.Contains(edits, "fixed") {
		t.Errorf("edits = %s", edits)
	}
}

func TestSetupRequiresAdmin(t *testing.T) {
	h := newMatchHarness(t)
	keeper := h.login(t, "keeper")
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/event", `{}`},
		{http.MethodPost, "/api/v1/teams", `{"teams":[]}`},
		{http.MethodDelete, "/api/v1/teams/1", ""},
		{http.MethodPost, "/api/v1/schedule/generate", `{}`},
	} {
		h.wantStatus(t, keeper, c.method, c.path, c.body, http.StatusForbidden)
	}
	h.wantStatus(t, newClient(t), http.MethodPut, "/api/v1/alliances", `{"alliances":[]}`, http.StatusUnauthorized)
}

func TestOnlyFieldStaffFeedTheSensor(t *testing.T) {
	h := newMatchHarness(t)
	const sensor = `{"command":"fuel_sensor","alliance":"red","total":5}`
	h.wantStatus(t, h.login(t, "keeper"), http.MethodPost, "/api/v1/match/score", sensor, http.StatusForbidden)
	h.wantStatus(t, h.login(t, "referee"), http.MethodPost, "/api/v1/match/score", sensor, http.StatusForbidden)

	fta := h.login(t, "fta")
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/field/commands",
		`{"command":"load_match","match":{"type":"test","number":1,"teams":[1,2,3,4,5,6]}}`, http.StatusOK)
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/match/score", sensor, http.StatusOK)
}

func TestStreamCarriesLiveScore(t *testing.T) {
	h := newMatchHarness(t)
	conn := dialStream(t, h)
	readStream(t, conn)
	fta := h.login(t, "fta")
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/field/commands",
		`{"command":"load_match","match":{"type":"test","number":1,"teams":[1,2,3,4,5,6]}}`, http.StatusOK)
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/match/score",
		`{"command":"adjust_fuel","alliance":"red","shift":0,"delta":7}`, http.StatusOK)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		message := readStream(t, conn)
		match, ok := message["match"].(map[string]any)
		if !ok {
			continue
		}
		summary := match["score"].(map[string]any)["redSummary"].(map[string]any)
		if summary["autoFuelPoints"] == float64(7) {
			return
		}
	}
	t.Fatal("stream never showed the score change")
}

func TestScheduleImport(t *testing.T) {
	h := newMatchHarness(t)
	admin := h.login(t, "root")
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams",
		`{"teams":[{"number":1},{"number":2},{"number":3},{"number":4},{"number":5},{"number":6}]}`, http.StatusOK)

	const header = "number,red1,red2,red3,blue1,blue2,blue3,red1_surrogate,red2_surrogate,red3_surrogate,blue1_surrogate,blue2_surrogate,blue3_surrogate\n"
	const path = "/api/v1/schedule/import?type=qualification&matchesPerTeam=1"
	good := header + "1,1,2,3,4,5,6,0,0,0,0,0,0\n"

	h.wantStatus(t, h.login(t, "keeper"), http.MethodPost, path, good, http.StatusForbidden)
	h.wantStatus(t, admin, http.MethodPost, path, "not,a,schedule\n", http.StatusUnprocessableEntity)
	h.wantStatus(t, admin, http.MethodPost, path, header+"1,1,2,3,4,5,99,0,0,0,0,0,0\n", http.StatusUnprocessableEntity)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/import?type=qualification&matchesPerTeam=x", good, http.StatusBadRequest)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/import?type=playoff&matchesPerTeam=1", good, http.StatusUnprocessableEntity)

	data := h.wantStatus(t, admin, http.MethodPost, path, good, http.StatusOK)
	if !strings.Contains(data, `"key":"qm1"`) {
		t.Errorf("imported = %s", data)
	}
}
