package api

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// Batch creation limits, so a typo cannot create hundreds of accounts.
const (
	maxBatchAccounts = 30
	maxBatchPrefix   = 20
)

func (s *Server) routeAccounts(mux *http.ServeMux) {
	// First-run setup has no session yet, so it guards itself.
	mux.HandleFunc("GET /api/v1/auth/setup", s.handleSetupStatus)
	mux.HandleFunc("POST /api/v1/auth/setup", s.handleSetupAdmin)
	mux.HandleFunc("POST /api/v1/auth/password", s.requireRole(s.handleChangeOwnPassword, anyRole...))

	mux.HandleFunc("GET /api/v1/users", s.requireRole(s.handleListUsers, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/users", s.requireRole(s.handleCreateUser, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/users/batch", s.requireRole(s.handleCreateUsers, auth.RoleAdmin))
	mux.HandleFunc("PATCH /api/v1/users/{id}", s.requireRole(s.handleUpdateUser, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/users/{id}/password", s.requireRole(s.handleResetPassword, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/auth/settings", s.requireRole(s.handleGetAuthSettings, auth.RoleAdmin))
	mux.HandleFunc("PUT /api/v1/auth/settings", s.requireRole(s.handleSaveAuthSettings, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/audit", s.requireRole(s.handleListAudit, auth.RoleAdmin))
}

// fromThisMachine reports whether the request came over loopback, that is, from
// a browser on the FMS machine itself.
func fromThisMachine(r *http.Request) bool {
	ip := net.ParseIP(remoteHost(r))
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	needed, err := s.Auth.NeedsSetup(r.Context())
	if err != nil {
		s.internalError(w, "setup status", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"needed": needed, "local": fromThisMachine(r)})
}

// handleSetupAdmin creates the first administrator. It only works from the FMS
// machine itself and only while no account exists, then signs that browser in.
func (s *Server) handleSetupAdmin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !fromThisMachine(r) {
		writeProblem(w, http.StatusForbidden, "setup-not-local", messages.New("setup.local_only"))
		return
	}
	user, err := s.Auth.SetUpAdmin(r.Context(), body.Password)
	switch {
	case errors.Is(err, auth.ErrSetupDone):
		writeProblem(w, http.StatusConflict, "setup-done", messages.New("setup.done"))
		return
	case errors.Is(err, auth.ErrInvalidUser):
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-user", messages.New("account.password_too_short"))
		return
	case err != nil:
		s.internalError(w, "set up admin", err)
		return
	}
	token, user, expires, err := s.Auth.Login(r.Context(), user.Username, body.Password)
	if err != nil {
		s.internalError(w, "sign in after setup", err)
		return
	}
	s.audit(r, user.Username, "setup.admin_created", "")
	s.setSessionCookie(w, token, expires)
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Current     string `json:"current"`
		Replacement string `json:"replacement"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		writeProblem(w, http.StatusUnauthorized, "unauthenticated", messages.New("auth.login_required"))
		return
	}
	err = s.Auth.ChangeOwnPassword(r.Context(), user, cookie.Value, body.Current, body.Replacement)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeProblem(w, http.StatusUnprocessableEntity, "wrong-password", messages.New("account.wrong_password"))
	case errors.Is(err, auth.ErrInvalidUser):
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-user", messages.New("account.new_password_too_short"))
	case err != nil:
		s.internalError(w, "change password", err)
	default:
		s.audit(r, user.Username, "user.password_changed", "own")
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, _ auth.User) {
	users, err := s.Auth.ListUsers(r.Context())
	if err != nil {
		s.internalError(w, "list users", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

// createdAccount is a new account with the password it was given, shown once.
type createdAccount struct {
	auth.User
	// Password is set only when the server generated it.
	Password string `json:"password,omitempty"`
}

func (s *Server) createAccount(r *http.Request, actor auth.User, username, password string, role auth.Role) (createdAccount, error) {
	generated := ""
	if password == "" {
		var err error
		if generated, err = auth.GeneratePassword(); err != nil {
			return createdAccount{}, err
		}
		password = generated
	}
	user, err := s.Auth.CreateUser(r.Context(), username, password, role)
	if err != nil {
		return createdAccount{}, err
	}
	s.audit(r, actor.Username, "user.created", user.Username+" as "+string(user.Role))
	return createdAccount{User: user, Password: generated}, nil
}

func (s *Server) writeAccountError(w http.ResponseWriter, operation string, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidUser):
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-user", messages.New("account.invalid"))
	case errors.Is(err, auth.ErrUsernameTaken):
		writeProblem(w, http.StatusConflict, "username-taken", messages.New("account.taken"))
	case errors.Is(err, auth.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("account.not_found"))
	case errors.Is(err, auth.ErrOwnAccount):
		writeProblem(w, http.StatusConflict, "own-account", messages.New("account.own"))
	case errors.Is(err, auth.ErrLastAdmin):
		writeProblem(w, http.StatusConflict, "last-admin", messages.New("account.last_admin"))
	default:
		s.internalError(w, operation, err)
	}
}

// handleCreateUser adds one account. Leaving the password empty asks the server
// to generate one, which the response carries once.
func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, actor auth.User) {
	var body struct {
		Username string    `json:"username"`
		Password string    `json:"password"`
		Role     auth.Role `json:"role"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	account, err := s.createAccount(r, actor, body.Username, body.Password, body.Role)
	if err != nil {
		s.writeAccountError(w, "create user", err)
		return
	}
	writeJSON(w, http.StatusCreated, account)
}

// handleCreateUsers makes numbered accounts with generated passwords, such as
// ref1 to ref6, for handing out on a printed sheet. Names already taken are
// reported and skipped.
func (s *Server) handleCreateUsers(w http.ResponseWriter, r *http.Request, actor auth.User) {
	var body struct {
		Prefix string    `json:"prefix"`
		From   int       `json:"from"`
		Count  int       `json:"count"`
		Role   auth.Role `json:"role"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	prefix := strings.TrimSpace(body.Prefix)
	if prefix == "" || len(prefix) > maxBatchPrefix || body.Count < 1 || body.Count > maxBatchAccounts || body.From < 0 {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-batch",
			messages.New("account.invalid_batch", "prefix", maxBatchPrefix, "count", maxBatchAccounts))
		return
	}
	created := []createdAccount{}
	skipped := []string{}
	for offset := range body.Count {
		username := prefix + strconv.Itoa(body.From+offset)
		account, err := s.createAccount(r, actor, username, "", body.Role)
		if errors.Is(err, auth.ErrUsernameTaken) {
			skipped = append(skipped, username)
			continue
		}
		if err != nil {
			s.writeAccountError(w, "create users", err)
			return
		}
		created = append(created, account)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": created, "skipped": skipped})
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request, actor auth.User) {
	id, ok := pathID(r)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("account.invalid_id"))
		return
	}
	var body struct {
		Role     *auth.Role `json:"role"`
		Disabled *bool      `json:"disabled"`
		Alliance *string    `json:"alliance"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	user, err := s.Auth.UpdateUser(r.Context(), actor, id, auth.UserChange{Role: body.Role, Disabled: body.Disabled, Alliance: body.Alliance})
	if err != nil {
		s.writeAccountError(w, "update user", err)
		return
	}
	s.audit(r, actor.Username, "user.updated",
		fmt.Sprintf("%s role %s disabled %t alliance %q", user.Username, user.Role, user.Disabled, user.Alliance))
	writeJSON(w, http.StatusOK, user)
}

// handleResetPassword sets someone's password; an empty password asks the server
// to generate one, returned once. Their sessions end.
func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request, actor auth.User) {
	id, ok := pathID(r)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("account.invalid_id"))
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	password, generated := body.Password, ""
	if password == "" {
		var err error
		if generated, err = auth.GeneratePassword(); err != nil {
			s.internalError(w, "generate password", err)
			return
		}
		password = generated
	}
	if err := s.Auth.SetPassword(r.Context(), id, password); err != nil {
		s.writeAccountError(w, "reset password", err)
		return
	}
	s.audit(r, actor.Username, "user.password_reset", strconv.FormatInt(id, 10))
	writeJSON(w, http.StatusOK, map[string]string{"password": generated})
}

func (s *Server) handleGetAuthSettings(w http.ResponseWriter, r *http.Request, _ auth.User) {
	minutes, err := s.Auth.IdleMinutes(r.Context())
	if err != nil {
		s.internalError(w, "auth settings", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{
		"idleMinutes":    minutes,
		"minIdleMinutes": auth.MinIdleMinutes,
		"maxIdleMinutes": auth.MaxIdleMinutes,
		"maxHours":       int(auth.SessionMaxLifetime / time.Hour),
	})
}

func (s *Server) handleSaveAuthSettings(w http.ResponseWriter, r *http.Request, actor auth.User) {
	var body struct {
		IdleMinutes int `json:"idleMinutes"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Auth.SetIdleMinutes(r.Context(), body.IdleMinutes); err != nil {
		if errors.Is(err, auth.ErrInvalidUser) {
			writeProblem(w, http.StatusUnprocessableEntity, "invalid",
				messages.New("account.invalid_idle", "min", auth.MinIdleMinutes, "max", auth.MaxIdleMinutes))
			return
		}
		s.internalError(w, "save auth settings", err)
		return
	}
	s.audit(r, actor.Username, "auth.settings_saved", strconv.Itoa(body.IdleMinutes))
	s.handleGetAuthSettings(w, r, actor)
}

// handleListAudit returns the audit log newest first, as JSON or, with
// format=csv, as a CSV download.
func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request, _ auth.User) {
	query := r.URL.Query()
	before, _ := strconv.ParseInt(query.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(query.Get("limit"))
	entries, err := s.Auth.ListAudit(r.Context(), auth.AuditFilter{
		Actor: query.Get("actor"), Action: query.Get("action"), BeforeID: before, Limit: limit,
	})
	if err != nil {
		s.internalError(w, "audit", err)
		return
	}
	if query.Get("format") != "csv" {
		writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rallypilot-audit.csv"`)
	// A byte order mark lets Excel read the Chinese details.
	_, _ = w.Write([]byte("\xef\xbb\xbf"))
	writer := csv.NewWriter(w)
	writer.UseCRLF = true
	_ = writer.Write([]string{"time", "actor", "action", "detail", "address"})
	for _, entry := range entries {
		_ = writer.Write([]string{
			time.Unix(entry.At, 0).Format(time.RFC3339), entry.Actor, entry.Action, entry.Detail, entry.RemoteAddr,
		})
	}
	writer.Flush()
}
