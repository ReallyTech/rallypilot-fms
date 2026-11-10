package api

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/publish"
)

type silentTarget struct{}

func (silentTarget) Publish(context.Context, publish.Document, publish.Attempt) (publish.Outcome, error) {
	return publish.Outcome{Revision: 1}, nil
}

func (silentTarget) Test(context.Context, publish.Document) (string, error) {
	return "連線正常", nil
}

func TestPublishingSettingsNeverReturnSecrets(t *testing.T) {
	h := newHarness(t)
	worker := publish.NewWorker(publish.Config{
		DB: h.server.DB.(*sql.DB), Log: slog.New(slog.DiscardHandler),
		Targets: map[string]publish.NewTarget{publish.TargetScoreboard: func(publish.Settings) publish.Target {
			return silentTarget{}
		}},
	})
	h.server.Publishing = worker
	admin := h.login(t, "root")

	settings := `{"scoreboard":{"enabled":true,"baseUrl":"http://scoreboard.test/","eventKey":"2026tw",
		"keyId":"fms","secret":"board-secret"},
		"tba":{"enabled":false,"eventCode":"2026TWTP","authId":"","readKey":"read-secret"}}`
	saved := h.wantStatus(t, admin, http.MethodPut, "/api/v1/publishing/settings", settings, http.StatusOK)
	read := h.wantStatus(t, admin, http.MethodGet, "/api/v1/publishing/settings", "", http.StatusOK)
	for _, body := range []string{saved, read} {
		leaked := strings.Contains(body, "board-secret") || strings.Contains(body, "read-secret")
		if leaked || !strings.Contains(body, `"secretSet":true`) || !strings.Contains(body, `"readKeySet":true`) {
			t.Errorf("secrets must never be returned: %s", body)
		}
	}

	// Saving the form as read back keeps the secrets; an empty string clears one.
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/publishing/settings", read, http.StatusOK)
	stored, err := worker.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stored.Scoreboard.Secret != "board-secret" || stored.TBA.ReadKey != "read-secret" ||
		stored.Scoreboard.BaseURL != "http://scoreboard.test" || stored.TBA.EventCode != "2026twtp" {
		t.Fatalf("stored settings: %+v", stored)
	}
	cleared := strings.Replace(read, `"readKeySet":true`, `"readKey":""`, 1)
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/publishing/settings", cleared, http.StatusOK)
	if stored, _ = worker.Settings(context.Background()); stored.TBA.ReadKey != "" {
		t.Errorf("an empty read key should clear it")
	}

	missingKey := strings.Replace(settings, `"keyId":"fms"`, `"keyId":""`, 1)
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/publishing/settings", missingKey, http.StatusUnprocessableEntity)

	if body := h.wantStatus(t, admin, http.MethodPost, "/api/v1/publishing/test", `{"target":"scoreboard"}`,
		http.StatusOK); !strings.Contains(body, "連線正常") {
		t.Errorf("test result: %s", body)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/publishing/resend", `{"target":"nowhere"}`, http.StatusNotFound)
	h.wantStatus(t, admin, http.MethodGet, "/api/v1/publishing/status", "", http.StatusOK)

	referee := h.login(t, "referee")
	h.wantStatus(t, referee, http.MethodGet, "/api/v1/publishing/settings", "", http.StatusForbidden)
}

func TestAwardWinnersStayPrivateUntilRevealed(t *testing.T) {
	h := newHarness(t)
	admin := h.login(t, "root")
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/awards",
		`{"awards":[{"key":"winner","name":"Winner","team":254},{"key":"spirit","name":"Spirit","team":1678,"published":true}]}`,
		http.StatusOK)

	public := h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/awards", "", http.StatusOK)
	if strings.Contains(public, "254") || !strings.Contains(public, "1678") || !strings.Contains(public, "Winner") {
		t.Fatalf("public awards before reveal: %s", public)
	}
	if staff := h.wantStatus(t, admin, http.MethodGet, "/api/v1/awards", "", http.StatusOK); !strings.Contains(staff, "254") {
		t.Errorf("staff should see every winner: %s", staff)
	}

	h.wantStatus(t, admin, http.MethodPut, "/api/v1/presentation", `{"award":{"key":"winner","revealed":true}}`, http.StatusOK)
	if public = h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/awards", "", http.StatusOK); !strings.Contains(public, "254") {
		t.Errorf("revealing the award should publish it: %s", public)
	}
}
