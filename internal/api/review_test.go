package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
)

func TestReviewPrivateResultsAndRoles(t *testing.T) {
	harness := newMatchHarness(t)
	admin := harness.login(t, "root")
	keeper := harness.login(t, "keeper")
	headRef := harness.login(t, "headref")
	harness.wantStatus(t, admin, http.MethodPost, "/api/v1/teams", `{"teams":[{"number":1},{"number":2},{"number":3},{"number":4},{"number":5},{"number":6}]}`, http.StatusOK)
	harness.wantStatus(t, admin, http.MethodPost, "/api/v1/schedule/generate", `{"type":"qualification","matchesPerTeam":1,"seed":1}`, http.StatusOK)
	harness.wantStatus(t, admin, http.MethodPost, "/api/v1/setup/activation", `{"type":"qualification"}`, http.StatusOK)
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/load", `{"key":"qm1"}`, http.StatusOK)
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"prestart"}`, http.StatusOK)
	deadline := time.Now().Add(5 * time.Second)
	for harness.server.Arena.Snapshot().State != arena.StatePrestarted {
		if time.Now().After(deadline) {
			t.Fatal("prestart timed out")
		}
		time.Sleep(time.Millisecond)
	}
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/field/commands", `{"command":"start"}`, http.StatusOK)
	harness.waitMatchStage(t, "review")
	harness.wantStatus(t, headRef, http.MethodPost, "/api/v1/match/confirm", "", http.StatusOK)
	harness.wantStatus(t, keeper, http.MethodPost, "/api/v1/match/commit", `{}`, http.StatusOK)
	for _, path := range []string{"/api/v1/review/matches", "/api/v1/review/matches/qm1"} {
		harness.wantStatus(t, http.DefaultClient, http.MethodGet, path, "", http.StatusUnauthorized)
		harness.wantStatus(t, harness.login(t, "referee"), http.MethodGet, path, "", http.StatusForbidden)
		for _, username := range []string{"root", "keeper", "headref", "fta"} {
			body := harness.wantStatus(t, harness.login(t, username), http.MethodGet, path, "", http.StatusOK)
			if !strings.Contains(body, `"committed"`) || !strings.Contains(body, `"totals"`) {
				t.Fatalf("missing private result: %s", body)
			}
		}
	}
	harness.wantStatus(t, http.DefaultClient, http.MethodGet, "/api/v1/matches/qm1/result", "", http.StatusNotFound)
}
