package api

import (
	"context"
	"net/http"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/nexus"
)

// NexusService keeps FMS and Nexus in step. *nexus.Service satisfies it.
type NexusService interface {
	Settings(ctx context.Context) (nexus.Settings, error)
	SaveSettings(ctx context.Context, settings nexus.Settings) error
	Status() nexus.Status
	Refresh()
	Public(ctx context.Context) (nexus.Public, error)
	LineupChangedByHand(ctx context.Context, matchKey string) (bool, error)
	FollowNexusLineup(ctx context.Context, matchKey string) error
}

func (s *Server) routeNexus(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/nexus/settings", s.requireRole(s.handleGetNexus, auth.RoleAdmin))
	mux.HandleFunc("PUT /api/v1/nexus/settings", s.requireRole(s.handleSaveNexus, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/nexus/status", s.requireRole(s.handleNexusStatus,
		auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/nexus/refresh", s.requireRole(s.handleNexusRefresh,
		auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/nexus/lineups/{key}/follow", s.requireRole(s.handleFollowNexusLineup,
		auth.RoleAdmin, auth.RoleScorekeeper))
	// Pit screens read this without a login; it holds what Nexus shows teams anyway.
	mux.HandleFunc("GET /api/v1/nexus/public", s.handleNexusPublic)
}

// publicNexus replaces the keys with whether each one is set.
type publicNexus struct {
	Enabled         bool   `json:"enabled"`
	EventCode       string `json:"eventCode"`
	APIKeySet       bool   `json:"apiKeySet"`
	AutoQueue       bool   `json:"autoQueue"`
	AutoQueueKeySet bool   `json:"autoQueueKeySet"`
	Lineups         bool   `json:"lineups"`
}

func nexusWithoutKeys(settings nexus.Settings) publicNexus {
	return publicNexus{
		Enabled: settings.Enabled, EventCode: settings.EventCode, APIKeySet: settings.APIKey != "",
		AutoQueue: settings.AutoQueue, AutoQueueKeySet: settings.AutoQueueKey != "", Lineups: settings.Lineups,
	}
}

func (s *Server) nexusAvailable(w http.ResponseWriter) bool {
	if s.Nexus == nil {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("nexus.unavailable"))
		return false
	}
	return true
}

func (s *Server) handleGetNexus(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if !s.nexusAvailable(w) {
		return
	}
	settings, err := s.Nexus.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "nexus settings", err)
		return
	}
	writeJSON(w, http.StatusOK, nexusWithoutKeys(settings))
}

func (s *Server) handleSaveNexus(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.nexusAvailable(w) {
		return
	}
	// A key left out or null keeps the stored one, a string replaces it, and an
	// empty string clears it.
	var body struct {
		Enabled         bool    `json:"enabled"`
		EventCode       string  `json:"eventCode"`
		APIKey          *string `json:"apiKey"`
		APIKeySet       bool    `json:"apiKeySet"`
		AutoQueue       bool    `json:"autoQueue"`
		AutoQueueKey    *string `json:"autoQueueKey"`
		AutoQueueKeySet bool    `json:"autoQueueKeySet"`
		Lineups         bool    `json:"lineups"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	current, err := s.Nexus.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "nexus settings", err)
		return
	}
	settings := nexus.Settings{
		Enabled: body.Enabled, EventCode: body.EventCode,
		APIKey:    keepUnlessGiven(current.APIKey, body.APIKey),
		AutoQueue: body.AutoQueue, AutoQueueKey: keepUnlessGiven(current.AutoQueueKey, body.AutoQueueKey),
		Lineups: body.Lineups,
	}
	if err := s.Nexus.SaveSettings(r.Context(), settings); err != nil {
		s.writeDomainError(w, "save nexus settings", err)
		return
	}
	s.audit(r, user.Username, "nexus.settings_saved", "")
	saved, err := s.Nexus.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "nexus settings", err)
		return
	}
	writeJSON(w, http.StatusOK, nexusWithoutKeys(saved))
}

func (s *Server) handleNexusStatus(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	if !s.nexusAvailable(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.Nexus.Status())
}

func (s *Server) handleNexusRefresh(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	if !s.nexusAvailable(w) {
		return
	}
	s.Nexus.Refresh()
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleFollowNexusLineup(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.nexusAvailable(w) {
		return
	}
	key := r.PathValue("key")
	if err := s.Nexus.FollowNexusLineup(r.Context(), key); err != nil {
		s.writeDomainError(w, "follow nexus lineup", err)
		return
	}
	s.audit(r, user.Username, "nexus.lineup_followed", key)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleNexusPublic(w http.ResponseWriter, r *http.Request) {
	if s.Nexus == nil {
		writeJSON(w, http.StatusOK, nexus.Public{Announcements: []nexus.PublicAnnouncement{}, Queue: map[string]nexus.QueueInfo{}, Pits: map[string]string{}})
		return
	}
	public, err := s.Nexus.Public(r.Context())
	if err != nil {
		s.writeDomainError(w, "nexus public", err)
		return
	}
	writeJSON(w, http.StatusOK, public)
}
