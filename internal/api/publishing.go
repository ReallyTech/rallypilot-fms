package api

import (
	"context"
	"net/http"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
)

// PublishingService sends results to external sites. *publish.Worker satisfies it.
type PublishingService interface {
	Settings(ctx context.Context) (publish.Settings, error)
	SaveSettings(ctx context.Context, settings publish.Settings) error
	Status(ctx context.Context) ([]publish.TargetStatus, error)
	// Test checks a target with the given settings, or the saved ones when nil.
	Test(ctx context.Context, target string, settings *publish.Settings) (string, error)
	SendAll(target string) error
	Preview(ctx context.Context) (publish.Document, error)
}

func (s *Server) routePublishing(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/publishing/settings", s.requireRole(s.handleGetPublishing, auth.RoleAdmin))
	mux.HandleFunc("PUT /api/v1/publishing/settings", s.requireRole(s.handleSavePublishing, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/publishing/status", s.requireRole(s.handlePublishingStatus,
		auth.RoleAdmin, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/publishing/test", s.requireRole(s.handleTestPublishing, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/publishing/resend", s.requireRole(s.handleResendPublishing,
		auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper))
	mux.HandleFunc("GET /api/v1/publishing/preview", s.requireRole(s.handlePublishingPreview, auth.RoleAdmin))
}

// publicPublishing replaces secrets with whether one is set.
type publicPublishing struct {
	Scoreboard struct {
		Enabled   bool   `json:"enabled"`
		BaseURL   string `json:"baseUrl"`
		EventKey  string `json:"eventKey"`
		KeyID     string `json:"keyId"`
		SecretSet bool   `json:"secretSet"`
	} `json:"scoreboard"`
	TBA struct {
		Enabled       bool   `json:"enabled"`
		EventCode     string `json:"eventCode"`
		AuthID        string `json:"authId"`
		AuthSecretSet bool   `json:"authSecretSet"`
		ReadKeySet    bool   `json:"readKeySet"`
	} `json:"tba"`
}

func withoutSecrets(settings publish.Settings) publicPublishing {
	var view publicPublishing
	view.Scoreboard.Enabled = settings.Scoreboard.Enabled
	view.Scoreboard.BaseURL = settings.Scoreboard.BaseURL
	view.Scoreboard.EventKey = settings.Scoreboard.EventKey
	view.Scoreboard.KeyID = settings.Scoreboard.KeyID
	view.Scoreboard.SecretSet = settings.Scoreboard.Secret != ""
	view.TBA.Enabled = settings.TBA.Enabled
	view.TBA.EventCode = settings.TBA.EventCode
	view.TBA.AuthID = settings.TBA.AuthID
	view.TBA.AuthSecretSet = settings.TBA.AuthSecret != ""
	view.TBA.ReadKeySet = settings.TBA.ReadKey != ""
	return view
}

func (s *Server) publishingAvailable(w http.ResponseWriter) bool {
	if s.Publishing == nil {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("publish.unavailable"))
		return false
	}
	return true
}

func (s *Server) handleGetPublishing(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if !s.publishingAvailable(w) {
		return
	}
	settings, err := s.Publishing.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "publishing settings", err)
		return
	}
	writeJSON(w, http.StatusOK, withoutSecrets(settings))
}

func (s *Server) handleSavePublishing(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.publishingAvailable(w) {
		return
	}
	var body publishingForm
	if !decodeJSON(w, r, &body) {
		return
	}
	current, err := s.Publishing.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "publishing settings", err)
		return
	}
	settings := body.merge(current)
	if err := s.Publishing.SaveSettings(r.Context(), settings); err != nil {
		s.writeDomainError(w, "save publishing settings", err)
		return
	}
	s.audit(r, user.Username, "publishing.settings_saved", "")
	saved, err := s.Publishing.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "publishing settings", err)
		return
	}
	writeJSON(w, http.StatusOK, withoutSecrets(saved))
}

// publishingForm is the settings as the form sends them. A secret left out or null
// keeps the stored one, a string replaces it, and an empty string clears it. The
// *Set flags GET returns are accepted and ignored.
type publishingForm struct {
	Scoreboard struct {
		Enabled   bool    `json:"enabled"`
		BaseURL   string  `json:"baseUrl"`
		EventKey  string  `json:"eventKey"`
		KeyID     string  `json:"keyId"`
		Secret    *string `json:"secret"`
		SecretSet bool    `json:"secretSet"`
	} `json:"scoreboard"`
	TBA struct {
		Enabled       bool    `json:"enabled"`
		EventCode     string  `json:"eventCode"`
		AuthID        string  `json:"authId"`
		AuthSecret    *string `json:"authSecret"`
		AuthSecretSet bool    `json:"authSecretSet"`
		ReadKey       *string `json:"readKey"`
		ReadKeySet    bool    `json:"readKeySet"`
	} `json:"tba"`
}

// merge fills in the secrets the form left out from the stored settings.
func (body publishingForm) merge(current publish.Settings) publish.Settings {
	return publish.Settings{
		Scoreboard: publish.ScoreboardSettings{
			Enabled: body.Scoreboard.Enabled, BaseURL: body.Scoreboard.BaseURL, EventKey: body.Scoreboard.EventKey,
			KeyID: body.Scoreboard.KeyID, Secret: keepUnlessGiven(current.Scoreboard.Secret, body.Scoreboard.Secret),
		},
		TBA: publish.TBASettings{
			Enabled: body.TBA.Enabled, EventCode: body.TBA.EventCode, AuthID: body.TBA.AuthID,
			AuthSecret: keepUnlessGiven(current.TBA.AuthSecret, body.TBA.AuthSecret),
			ReadKey:    keepUnlessGiven(current.TBA.ReadKey, body.TBA.ReadKey),
		},
	}
}

// keepUnlessGiven returns the stored secret unless the request gave a new one.
func keepUnlessGiven(stored string, given *string) string {
	if given == nil {
		return stored
	}
	return *given
}

func (s *Server) handlePublishingStatus(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if !s.publishingAvailable(w) {
		return
	}
	statuses, err := s.Publishing.Status(r.Context())
	if err != nil {
		s.writeDomainError(w, "publishing status", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": statuses})
}

func (s *Server) handleTestPublishing(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.publishingAvailable(w) {
		return
	}
	// Settings, when sent, are the form as it stands, so a test needs no save first.
	var body struct {
		Target   string          `json:"target"`
		Settings *publishingForm `json:"settings"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var unsaved *publish.Settings
	if body.Settings != nil {
		current, err := s.Publishing.Settings(r.Context())
		if err != nil {
			s.writeDomainError(w, "publishing settings", err)
			return
		}
		settings := body.Settings.merge(current)
		unsaved = &settings
	}
	message, err := s.Publishing.Test(r.Context(), body.Target, unsaved)
	s.audit(r, user.Username, "publishing.tested", body.Target)
	if err != nil {
		// The message says what the site rejected, which is what the operator needs.
		writeErrorProblem(w, http.StatusBadGateway, "publish-test-failed", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": message})
}

func (s *Server) handleResendPublishing(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.publishingAvailable(w) {
		return
	}
	var body struct {
		Target string `json:"target"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Publishing.SendAll(body.Target); err != nil {
		s.writeDomainError(w, "resend", err)
		return
	}
	s.audit(r, user.Username, "publishing.resend", body.Target)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handlePublishingPreview(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if !s.publishingAvailable(w) {
		return
	}
	doc, err := s.Publishing.Preview(r.Context())
	if err != nil {
		s.writeDomainError(w, "publishing preview", err)
		return
	}
	writeJSON(w, http.StatusOK, doc.Content)
}
