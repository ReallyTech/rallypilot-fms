package api

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
)

// lowerThirdRoles may edit captions and put them on the broadcast.
var lowerThirdRoles = []auth.Role{auth.RoleAdmin, auth.RoleScorekeeper}

func (s *Server) routeAwards(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/awards", s.handleListAwards)
	mux.HandleFunc("POST /api/v1/awards", s.requireRole(s.handleSaveAward, auth.RoleAdmin, auth.RoleScorekeeper))
	mux.HandleFunc("DELETE /api/v1/awards/{key}", s.requireRole(s.handleDeleteAward, auth.RoleAdmin, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/awards/upload", s.requireRole(s.handleUploadAwards, auth.RoleAdmin, auth.RoleScorekeeper))

	mux.HandleFunc("GET /api/v1/lower-thirds", s.requireRole(s.handleListLowerThirds, lowerThirdRoles...))
	mux.HandleFunc("POST /api/v1/lower-thirds", s.requireRole(s.handleSaveLowerThird, lowerThirdRoles...))
	mux.HandleFunc("DELETE /api/v1/lower-thirds/{id}", s.requireRole(s.handleDeleteLowerThird, lowerThirdRoles...))
	mux.HandleFunc("POST /api/v1/lower-thirds/{id}/move", s.requireRole(s.handleMoveLowerThird, lowerThirdRoles...))
}

func (s *Server) handleListAwards(w http.ResponseWriter, r *http.Request) {
	awards, err := s.Events.ListAwards(r.Context())
	if err != nil {
		s.writeDomainError(w, "list awards", err)
		return
	}
	// Winners stay private until the awards upload, even though the names show.
	if !s.signedIn(r) {
		for i, award := range awards {
			if !award.Published {
				awards[i] = award.WithoutWinner()
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"awards": awards})
}

func (s *Server) handleSaveAward(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body event.Award
	if !decodeJSON(w, r, &body) {
		return
	}
	saved, err := s.Events.SaveAward(r.Context(), body)
	if err != nil {
		s.writeDomainError(w, "save award", err)
		return
	}
	s.audit(r, user.Username, "event.award_saved", saved.Name)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteAward(w http.ResponseWriter, r *http.Request, user auth.User) {
	key := r.PathValue("key")
	if err := s.Events.DeleteAward(r.Context(), key); err != nil {
		s.writeDomainError(w, "delete award", err)
		return
	}
	s.audit(r, user.Username, "event.award_deleted", key)
	w.WriteHeader(http.StatusNoContent)
}

// handleUploadAwards sends every award to the external sites once the event is
// over. It is refused while no upload is turned on, where it would do nothing.
func (s *Server) handleUploadAwards(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.publishingAvailable(w) {
		return
	}
	statuses, err := s.Publishing.Status(r.Context())
	if err != nil {
		s.writeDomainError(w, "publishing status", err)
		return
	}
	if !slices.ContainsFunc(statuses, func(status publish.TargetStatus) bool { return status.Enabled }) {
		writeProblem(w, http.StatusConflict, "conflict", messages.New("publish.none_enabled"))
		return
	}
	count, err := s.Events.PublishAwards(r.Context())
	if err != nil {
		s.writeDomainError(w, "upload awards", err)
		return
	}
	s.audit(r, user.Username, "event.awards_uploaded", fmt.Sprintf("%d awards", count))
	writeJSON(w, http.StatusAccepted, map[string]int{"awards": count})
}

func (s *Server) handleListLowerThirds(w http.ResponseWriter, r *http.Request, _ auth.User) {
	captions, err := s.Events.LowerThirds(r.Context())
	if err != nil {
		s.writeDomainError(w, "list lower thirds", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lowerThirds": captions})
}

func (s *Server) handleSaveLowerThird(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body event.LowerThird
	if !decodeJSON(w, r, &body) {
		return
	}
	saved, err := s.Events.SaveLowerThird(r.Context(), body)
	if err != nil {
		s.writeDomainError(w, "save lower third", err)
		return
	}
	s.audit(r, user.Username, "lower_third.saved", strconv.FormatInt(saved.ID, 10))
	writeJSON(w, http.StatusOK, saved)
}

func lowerThirdID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("lower_third.invalid_id"))
		return 0, false
	}
	return id, true
}

func (s *Server) handleDeleteLowerThird(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := lowerThirdID(w, r)
	if !ok {
		return
	}
	if err := s.Events.DeleteLowerThird(r.Context(), id); err != nil {
		s.writeDomainError(w, "delete lower third", err)
		return
	}
	s.audit(r, user.Username, "lower_third.deleted", strconv.FormatInt(id, 10))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMoveLowerThird(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, ok := lowerThirdID(w, r)
	if !ok {
		return
	}
	var body struct {
		Up bool `json:"up"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Events.MoveLowerThird(r.Context(), id, body.Up); err != nil {
		s.writeDomainError(w, "move lower third", err)
		return
	}
	s.handleListLowerThirds(w, r, auth.User{})
}
