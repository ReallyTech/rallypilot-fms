package api

import (
	"io"
	"net/http"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/eventlogo"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// routeSetup registers event setup beyond the basics in match.go.
func (s *Server) routeSetup(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/setup/matches", s.requireRole(func(w http.ResponseWriter, r *http.Request, user auth.User) {
		matchType := field.MatchType(r.URL.Query().Get("type"))
		matches, err := s.Events.Matches(r.Context(), matchType)
		if err != nil {
			s.writeDomainError(w, "setup matches", err)
			return
		}
		metrics, err := s.Events.ScheduleMetrics(r.Context(), matchType)
		if err != nil {
			s.writeDomainError(w, "schedule metrics", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"matches": matches, "metrics": metrics})
	}, anyRole...))
	mux.HandleFunc("GET /api/v1/setup/activation", s.requireRole(s.handleActivation, anyRole...))
	mux.HandleFunc("POST /api/v1/setup/activation", s.requireRole(s.handleActivate, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/event/logo", s.requireRole(s.handleUploadLogo, auth.RoleAdmin))
	mux.HandleFunc("DELETE /api/v1/event/logo", s.requireRole(s.handleDeleteLogo, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/event/logo/{variant}", s.handleLogo)
}
func (s *Server) handleActivation(w http.ResponseWriter, r *http.Request, _ auth.User) {
	levels, err := s.Events.ActiveLevels(r.Context())
	if err != nil {
		s.writeDomainError(w, "activation", err)
		return
	}
	writeJSON(w, http.StatusOK, levels)
}
func (s *Server) handleActivate(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Type field.MatchType `json:"type"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Events.ActivateLevel(r.Context(), body.Type); err != nil {
		s.writeDomainError(w, "activate", err)
		return
	}
	s.audit(r, user.Username, "schedule.activate", string(body.Type))
	s.handleActivation(w, r, user)
}
func (s *Server) handleUploadLogo(w http.ResponseWriter, r *http.Request, user auth.User) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, eventlogo.MaxUploadBytes))
	if err != nil {
		writeProblem(w, http.StatusRequestEntityTooLarge, "invalid", messages.New("logo.too_large"))
		return
	}
	wide, square, err := eventlogo.Render(data)
	if err != nil {
		writeErrorProblem(w, http.StatusUnprocessableEntity, "invalid", err)
		return
	}
	if err = s.Events.SaveLogo(r.Context(), wide, square); err != nil {
		s.writeDomainError(w, "save logo", err)
		return
	}
	s.audit(r, user.Username, "event.logo", "upload")
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) handleDeleteLogo(w http.ResponseWriter, r *http.Request, user auth.User) {
	if err := s.Events.DeleteLogo(r.Context()); err != nil {
		s.writeDomainError(w, "delete logo", err)
		return
	}
	s.audit(r, user.Username, "event.logo", "delete")
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	data, err := s.Events.Logo(r.Context(), r.PathValue("variant"))
	if err != nil {
		s.writeDomainError(w, "logo", err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
