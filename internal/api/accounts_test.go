package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func TestFromThisMachine(t *testing.T) {
	for address, want := range map[string]bool{
		"127.0.0.1:5000": true, "[::1]:5000": true, "10.0.100.7:5000": false, "192.168.1.2:80": false,
	} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = address
		if got := fromThisMachine(request); got != want {
			t.Errorf("%s: %v, want %v", address, got, want)
		}
	}
}

func TestFirstRunSetupOverHTTP(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	service, err := auth.NewService(db)
	if err != nil {
		t.Fatal(err)
	}
	server := New(Config{Auth: service, DB: db, Log: slog.New(slog.DiscardHandler), Web: fstest.MapFS{}})
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	h := &harness{url: ts.URL, service: service, server: server}

	client := newClient(t)
	status := h.wantStatus(t, client, http.MethodGet, "/api/v1/auth/setup", "", http.StatusOK)
	if !strings.Contains(status, `"needed":true`) || !strings.Contains(status, `"local":true`) {
		t.Fatalf("setup status: %s", status)
	}
	h.wantStatus(t, client, http.MethodPost, "/api/v1/auth/setup", `{"password":"short"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, client, http.MethodPost, "/api/v1/auth/setup", `{"password":"`+testPassword+`"}`, http.StatusCreated)
	// The browser that set the password is signed in as the administrator.
	if me := h.wantStatus(t, client, http.MethodGet, "/api/v1/auth/me", "", http.StatusOK); !strings.Contains(me, `"admin"`) {
		t.Errorf("signed in after setup: %s", me)
	}
	h.wantStatus(t, newClient(t), http.MethodPost, "/api/v1/auth/setup", `{"password":"`+testPassword+`"}`, http.StatusConflict)
}

func TestAccountManagementOverHTTP(t *testing.T) {
	h := newHarness(t)
	admin := h.login(t, "root")

	created := h.wantStatus(t, admin, http.MethodPost, "/api/v1/users/batch",
		`{"prefix":"ref","from":1,"count":3,"role":"referee"}`, http.StatusCreated)
	var batch struct {
		Created []struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"created"`
		Skipped []string `json:"skipped"`
	}
	if err := json.Unmarshal([]byte(created), &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch.Created) != 3 || batch.Created[0].Username != "ref1" || len(batch.Created[2].Password) < 8 {
		t.Fatalf("batch: %s", created)
	}
	again := h.wantStatus(t, admin, http.MethodPost, "/api/v1/users/batch",
		`{"prefix":"ref","from":3,"count":2,"role":"referee"}`, http.StatusCreated)
	if !strings.Contains(again, `"skipped":["ref3"]`) {
		t.Errorf("taken names are skipped: %s", again)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/users/batch", `{"prefix":"x","count":99,"role":"referee"}`,
		http.StatusUnprocessableEntity)

	// The generated password works, and a role change signs the account out.
	ref1 := newClient(t)
	h.wantStatus(t, ref1, http.MethodPost, "/api/v1/auth/login",
		`{"username":"ref1","password":"`+batch.Created[0].Password+`"}`, http.StatusOK)
	id := strconv.FormatInt(batch.Created[0].ID, 10)
	h.wantStatus(t, admin, http.MethodPatch, "/api/v1/users/"+id, `{"role":"scorer"}`, http.StatusOK)
	h.wantStatus(t, ref1, http.MethodGet, "/api/v1/auth/me", "", http.StatusUnauthorized)

	reset := h.wantStatus(t, admin, http.MethodPost, "/api/v1/users/"+id+"/password", `{}`, http.StatusOK)
	var generated struct {
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(reset), &generated); err != nil || len(generated.Password) < 8 {
		t.Fatalf("reset: %s", reset)
	}
	h.wantStatus(t, ref1, http.MethodPost, "/api/v1/auth/login",
		`{"username":"ref1","password":"`+generated.Password+`"}`, http.StatusOK)
	h.wantStatus(t, ref1, http.MethodPost, "/api/v1/auth/password",
		`{"current":"wrong-password","replacement":"mine-now-123"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, ref1, http.MethodPost, "/api/v1/auth/password",
		`{"current":"`+generated.Password+`","replacement":"mine-now-123"}`, http.StatusNoContent)
	h.wantStatus(t, ref1, http.MethodGet, "/api/v1/auth/me", "", http.StatusOK)

	users := h.wantStatus(t, admin, http.MethodGet, "/api/v1/users", "", http.StatusOK)
	if strings.Contains(users, "password") || !strings.Contains(users, "lastLoginAt") {
		t.Errorf("user list: %s", users)
	}

	// An admin cannot lock themselves out.
	var me struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(h.wantStatus(t, admin, http.MethodGet, "/api/v1/auth/me", "", http.StatusOK)), &me); err != nil {
		t.Fatal(err)
	}
	h.wantStatus(t, admin, http.MethodPatch, "/api/v1/users/"+strconv.FormatInt(me.ID, 10), `{"disabled":true}`,
		http.StatusConflict)

	h.wantStatus(t, admin, http.MethodPut, "/api/v1/auth/settings", `{"idleMinutes":60}`, http.StatusUnprocessableEntity)
	if settings := h.wantStatus(t, admin, http.MethodPut, "/api/v1/auth/settings", `{"idleMinutes":300}`,
		http.StatusOK); !strings.Contains(settings, `"idleMinutes":300`) {
		t.Errorf("settings: %s", settings)
	}

	audit := h.wantStatus(t, admin, http.MethodGet, "/api/v1/audit?action=user.", "", http.StatusOK)
	if !strings.Contains(audit, "user.created") || strings.Contains(audit, "login.succeeded") {
		t.Errorf("audit filter: %s", audit)
	}
	csvBody := h.wantStatus(t, admin, http.MethodGet, "/api/v1/audit?format=csv", "", http.StatusOK)
	if !strings.HasPrefix(csvBody, "\xef\xbb\xbftime,actor,action") {
		t.Errorf("audit CSV: %.60q", csvBody)
	}

	referee := h.login(t, "referee")
	for _, path := range []string{"/api/v1/users", "/api/v1/audit", "/api/v1/auth/settings"} {
		h.wantStatus(t, referee, http.MethodGet, path, "", http.StatusForbidden)
	}
}
