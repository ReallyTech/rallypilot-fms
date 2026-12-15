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
	return "Connected", nil
}

func TestPublishingSettingsNeverReturnSecrets(t *testing.T) {
	h := newHarness(t)
	var testedWith publish.Settings
	worker := publish.NewWorker(publish.Config{
		DB: h.server.DB.(*sql.DB), Log: slog.New(slog.DiscardHandler),
		Targets: map[string]publish.NewTarget{publish.TargetScoreboard: func(settings publish.Settings) publish.Target {
			testedWith = settings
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
		http.StatusOK); !strings.Contains(body, "Connected") {
		t.Errorf("test result: %s", body)
	}
	// A test with the form's settings needs no save, and saves nothing.
	unsaved := strings.Replace(read, `"baseUrl":"http://scoreboard.test"`, `"baseUrl":"http://other.test"`, 1)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/publishing/test", `{"target":"scoreboard","settings":`+unsaved+`}`, http.StatusOK)
	if testedWith.Scoreboard.BaseURL != "http://other.test" || testedWith.Scoreboard.Secret != "board-secret" {
		t.Errorf("tested with %+v, want the form's address and the stored secret", testedWith.Scoreboard)
	}
	if stored, _ = worker.Settings(context.Background()); stored.Scoreboard.BaseURL != "http://scoreboard.test" {
		t.Errorf("a test must not save: %q", stored.Scoreboard.BaseURL)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/publishing/resend", `{"target":"nowhere"}`, http.StatusNotFound)
	h.wantStatus(t, admin, http.MethodGet, "/api/v1/publishing/status", "", http.StatusOK)

	referee := h.login(t, "referee")
	h.wantStatus(t, referee, http.MethodGet, "/api/v1/publishing/settings", "", http.StatusForbidden)
}

func TestAwardWinnersStayPrivateUntilUploaded(t *testing.T) {
	h := newHarness(t)
	worker := publish.NewWorker(publish.Config{
		DB: h.server.DB.(*sql.DB), Log: slog.New(slog.DiscardHandler),
		Targets: map[string]publish.NewTarget{publish.TargetScoreboard: func(publish.Settings) publish.Target {
			return silentTarget{}
		}},
	})
	h.server.Publishing = worker
	admin := h.login(t, "root")
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams",
		`{"teams":[{"number":254,"name":"Team 254","nickname":"Cheesy Poofs"}]}`, http.StatusOK)

	saved := h.wantStatus(t, admin, http.MethodPost, "/api/v1/awards", `{"name":"Safety","team":254}`, http.StatusOK)
	if !strings.Contains(saved, `"key":"award-`) || !strings.Contains(saved, `"kind":"judged"`) {
		t.Fatalf("saved award: %s", saved)
	}
	captions := h.wantStatus(t, admin, http.MethodGet, "/api/v1/lower-thirds", "", http.StatusOK)
	if !strings.Contains(captions, `"bottomText":"Team 254, Cheesy Poofs"`) || strings.Count(captions, `"topText":"Safety"`) != 2 {
		t.Fatalf("saving an award should add its two lower thirds: %s", captions)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/awards", `{"name":"Spirit","team":9999}`, http.StatusUnprocessableEntity)

	public := h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/awards", "", http.StatusOK)
	if strings.Contains(public, "254") || !strings.Contains(public, "Safety") {
		t.Fatalf("public awards before upload: %s", public)
	}
	if staff := h.wantStatus(t, admin, http.MethodGet, "/api/v1/awards", "", http.StatusOK); !strings.Contains(staff, "254") {
		t.Errorf("staff should see every winner: %s", staff)
	}

	// The upload only exists while an upload is turned on.
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/awards/upload", "", http.StatusConflict)
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/publishing/settings",
		`{"scoreboard":{"enabled":true,"baseUrl":"http://scoreboard.test","eventKey":"2026tw","keyId":"fms","secret":"s"},"tba":{}}`,
		http.StatusOK)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/awards/upload", "", http.StatusAccepted)
	if public = h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/awards", "", http.StatusOK); !strings.Contains(public, "254") {
		t.Errorf("uploading should publish the winners: %s", public)
	}
}
