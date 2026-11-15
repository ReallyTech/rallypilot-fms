package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/penguin04172/rallypilot-fms/internal/allianceselect"
	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/displays"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/flow"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

const testPassword = "correct-password"

type harness struct {
	url     string
	service *auth.Service
	server  *Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, nil)
}

func fieldFlow(db *sql.DB, a *arena.Arena) *flow.Flow {
	if a == nil {
		return nil
	}
	return flow.New(flow.Config{
		Log: slog.New(slog.DiscardHandler), DB: db, Arena: a,
		Results: results.NewService(db), Score: scoring.NewSession(), KeepArenaClock: true,
	})
}

func newHarnessWith(t *testing.T, fieldArena *arena.Arena, enableBroadcast ...bool) *harness {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	service, err := auth.NewService(db)
	if err != nil {
		t.Fatal(err)
	}
	for username, role := range map[string]auth.Role{"root": auth.RoleAdmin, "referee": auth.RoleReferee, "scorer": auth.RoleScorer} {
		if _, err := service.CreateUser(ctx, username, testPassword, role); err != nil {
			t.Fatal(err)
		}
	}
	resultService := results.NewService(db)
	var displayBroadcast *displays.Broadcast
	matchFlow := fieldFlow(db, fieldArena)
	if len(enableBroadcast) > 0 && enableBroadcast[0] {
		matchFlow = flow.New(flow.Config{
			Log: slog.New(slog.DiscardHandler), DB: db, Arena: fieldArena, Results: resultService, Score: scoring.NewSession(), KeepArenaClock: true,
			OnChange: func(topic string) { displayBroadcast.Notify(topic) },
			OnPosted: func(matchKey string) { displayBroadcast.Posted(matchKey) },
		})
	}
	server := New(Config{
		AllianceSelection: allianceselect.NewService(db, resultService),
		Displays:          &displays.Store{Database: db},
		AudienceRules:     &presentation.RuleStore{DB: db},
		Auth:              service,
		Arena:             fieldArena,
		Flow:              matchFlow,
		Events:            event.NewStore(db),
		Results:           resultService,
		DB:                db,
		Log:               slog.New(slog.DiscardHandler),
		Version:           "test",
		Web: fstest.MapFS{
			"index.html":    {Data: []byte("<html>app</html>")},
			"assets/app.js": {Data: []byte("console.log(1)")},
		},
	})
	if len(enableBroadcast) > 0 && enableBroadcast[0] {
		displayBroadcast = displays.NewBroadcast(server.Displays, server.Flow, fieldArena, resultService, server.Presentation, server.AllianceSelection)
		server.Broadcast = displayBroadcast
		broadcastContext, stopBroadcast := context.WithCancel(ctx)
		broadcastDone := make(chan struct{})
		go func() { defer close(broadcastDone); displayBroadcast.Run(broadcastContext) }()
		t.Cleanup(func() { stopBroadcast(); <-broadcastDone })
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return &harness{url: ts.URL, service: service, server: server}
}

func newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func (h *harness) do(t *testing.T, client *http.Client, method, path, body string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(method, h.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(data)
}

func (h *harness) login(t *testing.T, username string) *http.Client {
	t.Helper()
	client := newClient(t)
	body := `{"username":"` + username + `","password":"` + testPassword + `"}`
	if code, data := h.do(t, client, http.MethodPost, "/api/v1/auth/login", body); code != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, code, data)
	}
	return client
}

func TestHealthIsPublic(t *testing.T) {
	h := newHarness(t)
	code, body := h.do(t, http.DefaultClient, http.MethodGet, "/api/v1/health", "")
	if code != http.StatusOK || !strings.Contains(body, `"version":"test"`) {
		t.Fatalf("health: %d %s", code, body)
	}
}

func TestLoginLogoutFlow(t *testing.T) {
	h := newHarness(t)
	client := newClient(t)

	if code, _ := h.do(t, client, http.MethodGet, "/api/v1/auth/me", ""); code != http.StatusUnauthorized {
		t.Fatalf("me before login: %d", code)
	}

	client = h.login(t, "referee")
	code, body := h.do(t, client, http.MethodGet, "/api/v1/auth/me", "")
	if code != http.StatusOK || !strings.Contains(body, `"role":"referee"`) {
		t.Fatalf("me after login: %d %s", code, body)
	}

	if code, _ := h.do(t, client, http.MethodPost, "/api/v1/auth/logout", ""); code != http.StatusNoContent {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := h.do(t, client, http.MethodGet, "/api/v1/auth/me", ""); code != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", code)
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	h := newHarness(t)
	response, err := http.Post(h.url+"/api/v1/auth/login", "application/json",
		strings.NewReader(`{"username":"root","password":"`+testPassword+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	cookies := response.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie attributes: %+v", cookies)
	}
}

func TestUserAdminRequiresAdminRole(t *testing.T) {
	h := newHarness(t)
	const newUser = `{"username":"newref","password":"` + testPassword + `","role":"head_ref"}`

	referee := h.login(t, "referee")
	if code, _ := h.do(t, referee, http.MethodGet, "/api/v1/users", ""); code != http.StatusForbidden {
		t.Errorf("referee list users: %d", code)
	}
	if code, _ := h.do(t, referee, http.MethodPost, "/api/v1/users", newUser); code != http.StatusForbidden {
		t.Errorf("referee create user: %d", code)
	}

	admin := h.login(t, "root")
	if code, body := h.do(t, admin, http.MethodPost, "/api/v1/users", newUser); code != http.StatusCreated {
		t.Fatalf("admin create user: %d %s", code, body)
	}
	if code, _ := h.do(t, admin, http.MethodPost, "/api/v1/users", newUser); code != http.StatusConflict {
		t.Errorf("duplicate user: %d", code)
	}

	code, body := h.do(t, admin, http.MethodGet, "/api/v1/users", "")
	if code != http.StatusOK || !strings.Contains(body, "newref") {
		t.Fatalf("admin list users: %d %s", code, body)
	}
	if strings.Contains(strings.ToLower(body), "password") || strings.Contains(body, "$2a$") {
		t.Errorf("user list leaks password material: %s", body)
	}
}

func TestCrossSiteMutationIsRejected(t *testing.T) {
	h := newHarness(t)
	admin := h.login(t, "root")
	request, err := http.NewRequest(http.MethodPost, h.url+"/api/v1/users",
		strings.NewReader(`{"username":"evil","password":"`+testPassword+`","role":"admin"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response, err := admin.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site POST: %d", response.StatusCode)
	}
}

func TestLoginLockout(t *testing.T) {
	h := newHarness(t)
	client := newClient(t)
	const wrong = `{"username":"root","password":"wrong-password"}`

	for i := range loginMaxFailures {
		if code, _ := h.do(t, client, http.MethodPost, "/api/v1/auth/login", wrong); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, code)
		}
	}
	// The correct password is refused too until the lockout ends.
	correct := `{"username":"root","password":"` + testPassword + `"}`
	if code, _ := h.do(t, client, http.MethodPost, "/api/v1/auth/login", correct); code != http.StatusTooManyRequests {
		t.Fatalf("while locked: %d", code)
	}
	// Other operators at the same machine are unaffected.
	if code, _ := h.do(t, client, http.MethodPost, "/api/v1/auth/login",
		`{"username":"referee","password":"`+testPassword+`"}`); code != http.StatusOK {
		t.Fatalf("other user while locked: %d", code)
	}
}

func TestErrorsUseProblemJSON(t *testing.T) {
	h := newHarness(t)
	response, err := http.Get(h.url + "/api/v1/nope")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound ||
		!strings.HasPrefix(response.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("unknown API: %d %s", response.StatusCode, response.Header.Get("Content-Type"))
	}
	var problem struct {
		Type string `json:"type"`
	}
	if err := json.NewDecoder(response.Body).Decode(&problem); err != nil || !strings.HasSuffix(problem.Type, "not-found") {
		t.Fatalf("problem body: %+v err=%v", problem, err)
	}
}

func TestWebRouting(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		path string
		code int
		want string
	}{
		{"/", http.StatusOK, "app"},
		{"/audience", http.StatusOK, "app"},
		{"/assets/app.js", http.StatusOK, "console.log"},
		{"/assets/missing.js", http.StatusNotFound, ""},
	}
	for _, c := range cases {
		code, body := h.do(t, http.DefaultClient, http.MethodGet, c.path, "")
		if code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("GET %s: %d %q", c.path, code, body)
		}
	}
}

func TestWebHandlerWithoutBuild(t *testing.T) {
	recorder := httptest.NewRecorder()
	newWebHandler(fstest.MapFS{}).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("no front end build: %d", recorder.Code)
	}
}
