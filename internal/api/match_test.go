package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// playOneMatch finishes qm1, so rankings exist.
func (h *harness) playOneMatch(t *testing.T, keeper *http.Client) {
	t.Helper()
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{"key":"qm1"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	h.waitMatchStage(t, "review")
	h.wantStatus(t, h.login(t, "headref"), http.MethodPost, "/api/v1/match/confirm", "", http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/post", "", http.StatusOK)
}

// testMatchClock keeps matches short whatever the event's clock says.
var testMatchClock = season.Timeline{
	{Name: "auto", Kind: season.PhaseAuto, Duration: 20 * time.Millisecond},
	{Name: "teleop", Kind: season.PhaseTeleop, Duration: 20 * time.Millisecond},
}

// newMatchHarness runs a real arena and flow with a very short match.
func newMatchHarness(t *testing.T, enableBroadcast ...bool) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a := arena.New(slog.New(slog.DiscardHandler), fakeDS{}, arena.NoNetwork{}, testMatchClock)
	h := newHarnessWith(t, a, enableBroadcast...)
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
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/setup/activation", `{"type":"qualification"}`, http.StatusOK)

	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{"key":"qm1"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	h.waitMatchStage(t, "review")

	const adjust = `{"command":"adjust_fuel","alliance":"red","args":{"shift":6,"delta":12}}`
	// Scorers enter the game's scoring and may call a foul; referees call, edit and
	// remove fouls and give cards.
	scorer := h.login(t, "scorer")
	const foul = `{"command":"add_foul","alliance":"blue"}`
	const editFoul = `{"command":"update_foul","foulId":1,"major":true}`
	h.wantStatus(t, referee, http.MethodPost, "/api/v1/match/score", adjust, http.StatusForbidden)
	h.wantStatus(t, scorer, http.MethodPost, "/api/v1/match/score", foul, http.StatusOK)
	h.wantStatus(t, scorer, http.MethodPost, "/api/v1/match/score", editFoul, http.StatusForbidden)
	h.wantStatus(t, referee, http.MethodPost, "/api/v1/match/score", editFoul, http.StatusOK)
	h.wantStatus(t, scorer, http.MethodPost, "/api/v1/match/score", adjust, http.StatusOK)
	// A scorer bound to blue no longer scores red, without signing in again.
	bindScorer := func(alliance string) {
		t.Helper()
		users, err := h.service.ListUsers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, user := range users {
			if user.Username == "scorer" {
				if _, err := h.service.UpdateUser(context.Background(), user, user.ID, auth.UserChange{Alliance: &alliance}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	bindScorer("blue")
	h.wantStatus(t, scorer, http.MethodPost, "/api/v1/match/score", adjust, http.StatusForbidden)
	bindScorer("red")
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusConflict)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/confirm", "", http.StatusForbidden)
	h.wantStatus(t, headRef, http.MethodPost, "/api/v1/match/confirm", "", http.StatusOK)
	h.wantStatus(t, referee, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusForbidden)
	h.wantStatus(t, referee, http.MethodPost, "/api/v1/match/commit", `{"anyway":true}`, http.StatusForbidden)

	// A connected scoring tablet holds the commit until it submits.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	panel, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.url, "http")+"/api/v1/match/scoring-panel?alliance=red",
		&websocket.DialOptions{HTTPClient: scorer})
	if err != nil {
		t.Fatal(err)
	}
	defer panel.CloseNow()
	readPanel := func() string {
		t.Helper()
		_, data, err := panel.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := readPanel(); got != `{"submitted":false}` {
		t.Fatalf("panel status = %s", got)
	}
	// A second tablet for red also counts.
	second, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.url, "http")+"/api/v1/match/scoring-panel?alliance=red",
		&websocket.DialOptions{HTTPClient: headRef})
	if err != nil {
		t.Fatal(err)
	}
	if _, data, err := second.Read(ctx); err != nil || string(data) != `{"submitted":false}` {
		t.Fatalf("second tablet got %s, %v", data, err)
	}
	second.CloseNow()
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusConflict)
	if err := panel.Write(ctx, websocket.MessageText, []byte(`{"command":"submit"}`)); err != nil {
		t.Fatal(err)
	}
	if got := readPanel(); got != `{"submitted":true}` {
		t.Fatalf("panel status after submit = %s", got)
	}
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
	const sensor = `{"command":"fuel_sensor","alliance":"red","args":{"total":5}}`
	h.wantStatus(t, h.login(t, "keeper"), http.MethodPost, "/api/v1/match/score", sensor, http.StatusForbidden)
	h.wantStatus(t, h.login(t, "referee"), http.MethodPost, "/api/v1/match/score", sensor, http.StatusForbidden)

	fta := h.login(t, "fta")
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/field/commands",
		`{"command":"load_match","match":{"type":"test","number":1,"teams":[1,2,3,4,5,6]}}`, http.StatusOK)
	// Nothing scores before the match starts.
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	h.waitMatchStage(t, "finished")
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/match/score", sensor, http.StatusOK)
}

func TestStreamCarriesLiveScore(t *testing.T) {
	h := newMatchHarness(t)
	conn := dialStream(t, h)
	readStream(t, conn)
	fta := h.login(t, "fta")
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/field/commands",
		`{"command":"load_match","match":{"type":"test","number":1,"teams":[1,2,3,4,5,6]}}`, http.StatusOK)
	// Nothing scores before the match starts.
	h.wantStatus(t, fta, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	h.waitMatchStage(t, "finished")
	h.wantStatus(t, h.login(t, "root"), http.MethodPost, "/api/v1/match/score",
		`{"command":"adjust_fuel","alliance":"red","args":{"shift":0,"delta":7}}`, http.StatusOK)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		message := readStream(t, conn)
		match, ok := message["match"].(map[string]any)
		if !ok {
			continue
		}
		red := match["score"].(map[string]any)["red"].(map[string]any)
		if red["matchPoints"] == float64(7) {
			return
		}
	}
	t.Fatal("stream never showed the score change")
}

func TestSeasonsAndSettings(t *testing.T) {
	h := newMatchHarness(t)
	admin := h.login(t, "root")
	listing := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/seasons", "", http.StatusOK)
	for _, want := range []string{`"id":"frc2026"`, `"id":"generic"`, `"name":"shift_1"`, `"defaultSeconds":25`} {
		if !strings.Contains(listing, want) {
			t.Errorf("listing lacks %s: %s", want, listing)
		}
	}
	h.wantStatus(t, h.login(t, "keeper"), http.MethodPost, "/api/v1/event/season", `{"id":"generic"}`, http.StatusForbidden)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/event/season", `{"id":"nope"}`, http.StatusUnprocessableEntity)
	selected := h.wantStatus(t, admin, http.MethodPost, "/api/v1/event/season", `{"id":"generic"}`, http.StatusOK)
	if !strings.Contains(selected, `"seasonId":"generic"`) {
		t.Errorf("selected = %s", selected)
	}
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/event", `{"seasonId":"frc2026","teamsPerAlliance":3}`, http.StatusConflict)
	saved := h.wantStatus(t, admin, http.MethodPut, "/api/v1/event",
		`{"name":"Cup","teamsPerAlliance":2,"minorFoulPoints":3,"majorFoulPoints":9,"useDriverStations":false,"backupLimit":1,"phaseSeconds":{"auto":0}}`,
		http.StatusOK)
	if !strings.Contains(saved, `"teamsPerAlliance":2`) || !strings.Contains(saved, `"seasonId":"generic"`) {
		t.Errorf("saved = %s", saved)
	}
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/event", `{"teamsPerAlliance":4}`, http.StatusUnprocessableEntity)
}

func TestPresentationFollowsTheMatch(t *testing.T) {
	h := newMatchHarness(t)
	admin := h.login(t, "root")
	keeper := h.login(t, "keeper")
	audience := func() string {
		data := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/presentation", "", http.StatusOK)
		var state struct {
			Audience string `json:"audience"`
		}
		if err := json.Unmarshal([]byte(data), &state); err != nil {
			t.Fatal(err)
		}
		return state.Audience
	}
	if got := audience(); got != "blank" {
		t.Fatalf("starts on %q", got)
	}
	h.wantStatus(t, newClient(t), http.MethodPut, "/api/v1/presentation", `{"audience":"bracket"}`, http.StatusUnauthorized)
	h.wantStatus(t, keeper, http.MethodPut, "/api/v1/presentation", `{"audience":"results"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, keeper, http.MethodPut, "/api/v1/presentation",
		`{"audience":"message","message":{"title":"Lunch","subtitle":"Back at 1"}}`, http.StatusOK)
	if got := audience(); got != "message" {
		t.Errorf("mode = %q", got)
	}

	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams",
		`{"teams":[{"number":1},{"number":2},{"number":3},{"number":4},{"number":5},{"number":6}]}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/generate", `{"type":"qualification","matchesPerTeam":1,"seed":1}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/setup/activation", `{"type":"qualification"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{"key":"qm1"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"set_bypass_all"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	h.waitMatchStage(t, "review")

	headRef := h.login(t, "headref")
	h.wantStatus(t, headRef, http.MethodPost, "/api/v1/match/confirm", "", http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/post?display=false", "", http.StatusOK)
	if got := audience(); got == "results" {
		t.Error("posting without display still showed results")
	}
}

func TestBreakHoldsMatchStart(t *testing.T) {
	h := newMatchHarness(t)
	keeper := h.login(t, "keeper")
	h.wantStatus(t, http.DefaultClient, http.MethodPost, "/api/v1/break", `{"seconds":60}`, http.StatusUnauthorized)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/break", `{"seconds":0}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/break", `{"seconds":600,"label":"Lunch"}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands",
		`{"command":"load_match","match":{"type":"test","number":1,"teams":[1,2,3,4,5,6]}}`, http.StatusOK)
	blocked := h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusConflict)
	if !strings.Contains(blocked, `"code":"break.still_running"`) {
		t.Errorf("blocked = %s", blocked)
	}
	h.wantStatus(t, keeper, http.MethodDelete, "/api/v1/break", "", http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
}

func TestAllianceSelectionOverHTTP(t *testing.T) {
	h := newMatchHarness(t)
	admin := h.login(t, "root")
	keeper := h.login(t, "keeper")
	teams := []string{}
	for number := 101; number <= 112; number++ {
		teams = append(teams, `{"number":`+strconv.Itoa(number)+`}`)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams", `{"teams":[`+strings.Join(teams, ",")+`]}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/generate", `{"type":"qualification","matchesPerTeam":1,"seed":1}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/setup/activation", `{"type":"qualification"}`, http.StatusOK)

	idle := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/alliance-selection", "", http.StatusOK)
	if !strings.Contains(idle, `"active":false`) {
		t.Errorf("idle = %s", idle)
	}
	h.wantStatus(t, newClient(t), http.MethodPost, "/api/v1/alliance-selection/start", `{"numAlliances":2}`, http.StatusUnauthorized)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/finish", "", http.StatusConflict)

	// Ranking needs at least recomputing once; with no results every team is unranked.
	h.playOneMatch(t, keeper)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/start", `{"numAlliances":99}`, http.StatusUnprocessableEntity)
	started := h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/start", `{"numAlliances":2}`, http.StatusOK)
	var view struct {
		CurrentSeed int `json:"currentSeed"`
		Available   []struct {
			Team int `json:"team"`
		} `json:"available"`
	}
	if err := json.Unmarshal([]byte(started), &view); err != nil {
		t.Fatal(err)
	}
	if view.CurrentSeed != 1 || len(view.Available) != 10 {
		t.Fatalf("started = %s", started)
	}
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/start", `{"numAlliances":2}`, http.StatusConflict)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/action", `{"action":"nope"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/finish", "", http.StatusConflict)
	for step := range 4 {
		body := `{"action":"accept","team":` + strconv.Itoa(view.Available[step].Team) + `}`
		h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/action", body, http.StatusOK)
	}
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/alliance-selection/finish", "", http.StatusOK)
	saved := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/alliances", "", http.StatusOK)
	if strings.Count(saved, `"seed"`) != 2 {
		t.Errorf("alliances = %s", saved)
	}
	h.wantStatus(t, keeper, http.MethodDelete, "/api/v1/alliance-selection", "", http.StatusNoContent)
}

func TestBackupNeedsConfirmationOverHTTP(t *testing.T) {
	h := newMatchHarness(t)
	admin := h.login(t, "root")
	keeper := h.login(t, "keeper")
	teams := []string{}
	for number := 1; number <= 7; number++ {
		teams = append(teams, `{"number":`+strconv.Itoa(number)+`}`)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams", `{"teams":[`+strings.Join(teams, ",")+`]}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPut, "/api/v1/alliances",
		`{"alliances":[{"seed":1,"picks":[1,2,3]},{"seed":2,"picks":[4,5,6]}]}`, http.StatusOK)
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/playoffs/generate", `{"format":"single_elimination"}`, http.StatusOK)

	const lineup = `"key":"f1m1","teams":[7,2,3,4,5,6]`
	refused := h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{`+lineup+`}`, http.StatusConflict)
	if !strings.Contains(refused, "backup-confirmation") {
		t.Errorf("refused = %s", refused)
	}
	if strings.Contains(refused, "needs confirmation") {
		t.Errorf("the error kind's name reached the operator: %s", refused)
	}
	h.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{`+lineup+`,"confirmBackup":true}`, http.StatusOK)
	alliances := h.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/alliances", "", http.StatusOK)
	if !strings.Contains(alliances, `"backups":[7]`) {
		t.Errorf("alliances = %s", alliances)
	}
	h.wantStatus(t, h.login(t, "referee"), http.MethodDelete, "/api/v1/alliances/1/backups/7", "", http.StatusForbidden)
	h.wantStatus(t, keeper, http.MethodDelete, "/api/v1/alliances/1/backups/99", "", http.StatusNotFound)
	h.wantStatus(t, keeper, http.MethodDelete, "/api/v1/alliances/1/backups/7", "", http.StatusOK)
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
