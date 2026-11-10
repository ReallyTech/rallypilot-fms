package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/allianceselect"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
)

const maxBreakSeconds = 3600

// routeAllianceSelection registers the live alliance selection, backup teams and
// breaks between matches.
func (s *Server) routeAllianceSelection(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/alliance-selection", s.handleGetSelection)
	mux.HandleFunc("POST /api/v1/alliance-selection/start", s.requireRole(s.handleStartSelection, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/alliance-selection/action", s.requireRole(s.handleSelectionAction, auth.RoleScorekeeper, auth.RoleFTA))
	mux.HandleFunc("POST /api/v1/alliance-selection/finish", s.requireRole(s.handleFinishSelection, auth.RoleScorekeeper))
	mux.HandleFunc("DELETE /api/v1/alliance-selection", s.requireRole(s.handleCancelSelection, auth.RoleScorekeeper))
	mux.HandleFunc("DELETE /api/v1/alliances/{seed}/backups/{team}", s.requireRole(s.handleRemoveBackup, auth.RoleScorekeeper, auth.RoleHeadRef))
	mux.HandleFunc("POST /api/v1/break", s.requireRole(s.handleStartBreak, auth.RoleScorekeeper, auth.RoleFTA))
	mux.HandleFunc("DELETE /api/v1/break", s.requireRole(s.handleEndBreak, auth.RoleScorekeeper, auth.RoleFTA))
}

func (s *Server) handleGetSelection(w http.ResponseWriter, r *http.Request) {
	view, err := s.AllianceSelection.Current(r.Context())
	if err != nil {
		s.writeDomainError(w, "alliance selection", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleStartSelection(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		NumAlliances int `json:"numAlliances"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// The event settings decide the count; a request may still name one.
	if body.NumAlliances == 0 {
		settings, err := s.Events.Settings(r.Context())
		if err != nil {
			s.writeDomainError(w, "start alliance selection", err)
			return
		}
		body.NumAlliances = settings.NumAlliances
	}
	view, err := s.AllianceSelection.Begin(r.Context(), body.NumAlliances)
	if err != nil {
		s.writeDomainError(w, "start alliance selection", err)
		return
	}
	s.audit(r, user.Username, "alliance_selection.start", strconv.Itoa(body.NumAlliances))
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSelectionAction(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Action allianceselect.Action `json:"action"`
		Team   int                   `json:"team,omitempty"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	view, err := s.AllianceSelection.Apply(r.Context(), body.Action, body.Team)
	if err != nil {
		s.writeDomainError(w, "alliance selection step", err)
		return
	}
	s.audit(r, user.Username, "alliance_selection."+string(body.Action), strconv.Itoa(body.Team))
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleFinishSelection(w http.ResponseWriter, r *http.Request, user auth.User) {
	if err := s.AllianceSelection.Finish(r.Context()); err != nil {
		s.writeDomainError(w, "finish alliance selection", err)
		return
	}
	s.audit(r, user.Username, "alliance_selection.finish", "")
	s.handleListAlliances(w, r)
}

func (s *Server) handleCancelSelection(w http.ResponseWriter, r *http.Request, user auth.User) {
	if err := s.AllianceSelection.Cancel(r.Context()); err != nil {
		s.writeDomainError(w, "cancel alliance selection", err)
		return
	}
	s.audit(r, user.Username, "alliance_selection.cancel", "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRemoveBackup(w http.ResponseWriter, r *http.Request, user auth.User) {
	seed, seedErr := strconv.Atoi(r.PathValue("seed"))
	team, teamErr := strconv.Atoi(r.PathValue("team"))
	if seedErr != nil || teamErr != nil {
		writeProblem(w, http.StatusBadRequest, "invalid", "聯盟或隊號格式錯誤")
		return
	}
	if err := s.Results.RemoveBackup(r.Context(), seed, team); err != nil {
		s.writeDomainError(w, "remove backup", err)
		return
	}
	s.audit(r, user.Username, "alliance.backup_removed", fmt.Sprintf("alliance %d team %d", seed, team))
	s.handleListAlliances(w, r)
}

func (s *Server) handleStartBreak(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Seconds      int    `json:"seconds"`
		Label        string `json:"label"`
		NextMatchKey string `json:"nextMatchKey,omitempty"`
		// HideTimer leaves the audience display as it is.
		HideTimer bool `json:"hideTimer,omitempty"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Seconds < 1 || body.Seconds > maxBreakSeconds {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid", "休息時間必須是 1 到 3600 秒")
		return
	}
	s.Presentation.StartBreak(presentation.BreakTimer{
		EndsAtMs:     time.Now().Add(time.Duration(body.Seconds) * time.Second).UnixMilli(),
		Label:        body.Label,
		NextMatchKey: body.NextMatchKey,
	}, !body.HideTimer)
	s.audit(r, user.Username, "break.start", fmt.Sprintf("%d seconds: %s", body.Seconds, body.Label))
	writeJSON(w, http.StatusOK, s.Presentation.State())
}

func (s *Server) handleEndBreak(w http.ResponseWriter, r *http.Request, user auth.User) {
	s.Presentation.EndBreak()
	s.audit(r, user.Username, "break.end", "")
	writeJSON(w, http.StatusOK, s.Presentation.State())
}
