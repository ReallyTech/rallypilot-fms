package api

import (
	"context"
	"net/http"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/recording"
)

// RecordingService records matches with OBS. *recording.Service satisfies it.
type RecordingService interface {
	Settings(ctx context.Context) (recording.Settings, error)
	SaveSettings(ctx context.Context, settings recording.Settings) error
	Status() recording.Status
	Reconnect()
	ApplyCanvas(ctx context.Context) error
	Files(ctx context.Context) ([]recording.File, error)
}

func (s *Server) routeRecording(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/recording/settings", s.requireRole(s.handleGetRecording, auth.RoleAdmin))
	mux.HandleFunc("PUT /api/v1/recording/settings", s.requireRole(s.handleSaveRecording, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/recording/status", s.requireRole(s.handleRecordingStatus,
		auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/recording/reconnect", s.requireRole(s.handleRecordingReconnect,
		auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/recording/canvas", s.requireRole(s.handleRecordingCanvas, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/recording/files", s.requireRole(s.handleRecordingFiles, auth.RoleAdmin))
}

// publicRecording replaces the password with whether one is set.
type publicRecording struct {
	Enabled          bool   `json:"enabled"`
	Host             string `json:"host"`
	Port             int    `json:"port"`
	PasswordSet      bool   `json:"passwordSet"`
	CoverSeconds     int    `json:"coverSeconds"`
	StopDelaySeconds int    `json:"stopDelaySeconds"`
	FPS              int    `json:"fps"`
}

func recordingWithoutPassword(settings recording.Settings) publicRecording {
	return publicRecording{
		Enabled: settings.Enabled, Host: settings.Host, Port: settings.Port,
		PasswordSet: settings.Password != "", CoverSeconds: settings.CoverSeconds,
		StopDelaySeconds: settings.StopDelaySeconds, FPS: settings.FPS,
	}
}

func (s *Server) recordingAvailable(w http.ResponseWriter) bool {
	if s.Recording == nil {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("recording.unavailable"))
		return false
	}
	return true
}

func (s *Server) handleGetRecording(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if !s.recordingAvailable(w) {
		return
	}
	settings, err := s.Recording.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "recording settings", err)
		return
	}
	writeJSON(w, http.StatusOK, recordingWithoutPassword(settings))
}

func (s *Server) handleSaveRecording(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.recordingAvailable(w) {
		return
	}
	// A password left out or null keeps the stored one, a string replaces it,
	// and an empty string clears it.
	var body struct {
		Enabled          bool    `json:"enabled"`
		Host             string  `json:"host"`
		Port             int     `json:"port"`
		Password         *string `json:"password"`
		PasswordSet      bool    `json:"passwordSet"`
		CoverSeconds     int     `json:"coverSeconds"`
		StopDelaySeconds int     `json:"stopDelaySeconds"`
		FPS              int     `json:"fps"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	current, err := s.Recording.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "recording settings", err)
		return
	}
	settings := recording.Settings{
		Enabled: body.Enabled, Host: body.Host, Port: body.Port,
		Password:     keepUnlessGiven(current.Password, body.Password),
		CoverSeconds: body.CoverSeconds, StopDelaySeconds: body.StopDelaySeconds, FPS: body.FPS,
	}
	if err := s.Recording.SaveSettings(r.Context(), settings); err != nil {
		s.writeDomainError(w, "save recording settings", err)
		return
	}
	s.audit(r, user.Username, "recording.settings_saved", "")
	saved, err := s.Recording.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "recording settings", err)
		return
	}
	writeJSON(w, http.StatusOK, recordingWithoutPassword(saved))
}

func (s *Server) handleRecordingStatus(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	if !s.recordingAvailable(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.Recording.Status())
}

func (s *Server) handleRecordingReconnect(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.recordingAvailable(w) {
		return
	}
	s.Recording.Reconnect()
	s.audit(r, user.Username, "recording.reconnect", "")
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleRecordingCanvas(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.recordingAvailable(w) {
		return
	}
	if err := s.Recording.ApplyCanvas(r.Context()); err != nil {
		s.writeDomainError(w, "apply OBS canvas", err)
		return
	}
	s.audit(r, user.Username, "recording.canvas_applied", "")
	writeJSON(w, http.StatusOK, s.Recording.Status())
}

func (s *Server) handleRecordingFiles(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if !s.recordingAvailable(w) {
		return
	}
	files, err := s.Recording.Files(r.Context())
	if err != nil {
		s.writeDomainError(w, "recording files", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}
