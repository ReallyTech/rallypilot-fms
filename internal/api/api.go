// Package api serves the REST API and the embedded web UI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/allianceselect"
	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/displays"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/flow"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/stationnode"
	"github.com/penguin04172/rallypilot-fms/internal/tbaimport"
)

const (
	sessionCookie = "rallypilot_session"
	maxBodyBytes  = 64 << 10
)

// Pinger reports database health. *sql.DB satisfies it.
type Pinger interface {
	PingContext(ctx context.Context) error
}

// Config holds a Server's dependencies.
type Config struct {
	StationNodes      *stationnode.Hub
	Auth              *auth.Service
	Arena             *arena.Arena
	Flow              *flow.Flow
	Events            *event.Store
	Results           *results.Service
	AllianceSelection *allianceselect.Service
	// Displays stores named screens, and StaticDir holds per-event media files; empty
	// means a static folder in the working directory.
	Displays  *displays.Store
	StaticDir string
	// Presentation may be left nil; a Server then starts its own.
	Presentation *presentation.Service
	Telemetry    TelemetryExporter
	// FieldDevices drives the field hardware. Nil leaves only the stored settings.
	FieldDevices FieldDeviceService
	// TBAImport imports team details and avatars; nil disables its endpoints.
	TBAImport *tbaimport.Importer
	// DSTiming reports Driver Station packet timing for diagnostics; nil leaves it out.
	DSTiming SendTiming
	// Publishing sends results to external sites. Nil disables its endpoints.
	Publishing PublishingService
	DB         Pinger
	Log        *slog.Logger
	Version    string
	Web        fs.FS // Built front end. May lack index.html in a Go-only build.
	// SecureCookies must be set when served over HTTPS. The default deployment
	// is plain HTTP on an isolated field network.
	SecureCookies bool
}

// Server routes HTTP requests.
type Server struct {
	Config
	limiter *loginLimiter
	// displayHub tracks the browsers now showing displays.
	displayHub *displays.Hub
	// fieldStreams counts open field stream subscribers, for diagnostics.
	fieldStreams atomic.Int64
	startedAt    time.Time
}

// New returns a Server for cfg.
func New(cfg Config) *Server {
	if cfg.Presentation == nil {
		cfg.Presentation = presentation.New(presentation.DefaultScoreDwell)
	}
	return &Server{Config: cfg, limiter: newLoginLimiter(), displayHub: displays.NewHub(), startedAt: time.Now()}
}

// Handler returns the root handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/me", s.requireRole(s.handleMe, anyRole...))
	mux.HandleFunc("GET /api/v1/users", s.requireRole(s.handleListUsers, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/users", s.requireRole(s.handleCreateUser, auth.RoleAdmin))
	s.routeField(mux)
	s.routeMatches(mux)
	s.routeSetup(mux)
	s.routeReview(mux)
	s.routeDisplays(mux)
	s.routeStationNodes(mux)
	s.routeAllianceSelection(mux)
	s.routeDevices(mux)
	s.routePublishing(mux)
	s.routeTBA(mux)
	s.routeDiagnostics(mux)
	s.routeReports(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeProblem(w, http.StatusNotFound, "not-found", "找不到此 API")
	})
	mux.Handle("/", newWebHandler(s.Web))

	// Blocks cross-site state-changing requests using Fetch metadata and Origin.
	return secureHeaders(http.NewCrossOriginProtection().Handler(mux))
}

var anyRole = []auth.Role{auth.RoleFTA, auth.RoleScorekeeper, auth.RoleHeadRef, auth.RoleReferee}

type authedHandler func(http.ResponseWriter, *http.Request, auth.User)

func (s *Server) requireRole(next authedHandler, roles ...auth.Role) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil {
			writeProblem(w, http.StatusUnauthorized, "unauthenticated", "請先登入")
			return
		}
		user, err := s.Auth.Authenticate(r.Context(), cookie.Value)
		if errors.Is(err, auth.ErrUnauthenticated) {
			writeProblem(w, http.StatusUnauthorized, "unauthenticated", "請先登入")
			return
		}
		if err != nil {
			s.internalError(w, "authenticate", err)
			return
		}
		if !user.Can(roles...) {
			writeProblem(w, http.StatusForbidden, "forbidden", "權限不足")
			return
		}
		next(w, r, user)
	}
}

// signedIn reports whether the request carries a valid session, for public
// endpoints that show staff more than the audience. Any failure counts as not
// signed in, which only ever shows less.
func (s *Server) signedIn(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	_, err = s.Auth.Authenticate(r.Context(), cookie.Value)
	return err == nil
}

// matchState returns the full match state for staff and the public view otherwise.
func (s *Server) matchState(staff bool) flow.State {
	if staff {
		return s.Flow.State()
	}
	return s.Flow.PublicState()
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	status, code := "ok", http.StatusOK
	if err := s.DB.PingContext(r.Context()); err != nil {
		s.Log.Error("health check failed", "error", err)
		status, code = "degraded", http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status, "version": s.Version})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}

	remote := remoteHost(r)
	key := strings.ToLower(strings.TrimSpace(body.Username)) + "|" + remote
	if wait := s.limiter.retryAfter(key); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeProblem(w, http.StatusTooManyRequests, "too-many-attempts", "登入失敗次數過多，請稍後再試")
		return
	}

	token, user, expires, err := s.Auth.Login(r.Context(), body.Username, body.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		s.limiter.recordFailure(key)
		s.audit(r, body.Username, "login.failed", "")
		writeProblem(w, http.StatusUnauthorized, "invalid-credentials", "帳號或密碼錯誤")
		return
	}
	if err != nil {
		s.internalError(w, "login", err)
		return
	}
	s.limiter.recordSuccess(key)
	s.audit(r, user.Username, "login.succeeded", "")

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Auth.Logout(r.Context(), cookie.Value); err != nil {
			s.internalError(w, "logout", err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, user auth.User) {
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, _ auth.User) {
	users, err := s.Auth.ListUsers(r.Context())
	if err != nil {
		s.internalError(w, "list users", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, actor auth.User) {
	var body struct {
		Username string    `json:"username"`
		Password string    `json:"password"`
		Role     auth.Role `json:"role"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	user, err := s.Auth.CreateUser(r.Context(), body.Username, body.Password, body.Role)
	switch {
	case errors.Is(err, auth.ErrInvalidUser):
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-user", err.Error())
	case errors.Is(err, auth.ErrUsernameTaken):
		writeProblem(w, http.StatusConflict, "username-taken", "帳號已存在")
	case err != nil:
		s.internalError(w, "create user", err)
	default:
		s.audit(r, actor.Username, "user.created", user.Username+" as "+string(user.Role))
		writeJSON(w, http.StatusCreated, user)
	}
}

// audit never fails the request: losing a log line must not stop operators.
func (s *Server) audit(r *http.Request, actor, action, detail string) {
	if err := s.Auth.Audit(r.Context(), actor, action, detail, remoteHost(r)); err != nil {
		s.Log.Error("audit write failed", "action", action, "error", err)
	}
}

func (s *Server) internalError(w http.ResponseWriter, operation string, err error) {
	s.Log.Error("request failed", "operation", operation, "error", err)
	writeProblem(w, http.StatusInternalServerError, "internal", "伺服器發生錯誤")
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid-json", "請求內容不是有效的 JSON")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

// writeProblem sends an RFC 9457 error, the same format Scoreboard uses.
func writeProblem(w http.ResponseWriter, code int, problemType, detail string) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "urn:rallypilot:problem:" + problemType,
		"title":  http.StatusText(code),
		"status": code,
		"detail": detail,
	})
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// newWebHandler serves static files, falling back to index.html so client-side
// routes such as /audience survive a reload on a display machine.
func newWebHandler(web fs.FS) http.Handler {
	index, err := fs.ReadFile(web, "index.html")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "前端尚未建置：請先執行 npm run build --prefix web", http.StatusServiceUnavailable)
		})
	}
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(web, name); err == nil && !info.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}
