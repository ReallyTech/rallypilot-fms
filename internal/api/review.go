package api

import (
	"net/http"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// routeReview registers match review, where operators read results not yet public.
func (s *Server) routeReview(mux *http.ServeMux) {
	roles := []auth.Role{auth.RoleScorekeeper, auth.RoleHeadRef, auth.RoleFTA, auth.RoleAdmin}
	mux.HandleFunc("GET /api/v1/review/matches", s.requireRole(s.handleReviewMatches, roles...))
	mux.HandleFunc("GET /api/v1/review/matches/{key}", s.requireRole(s.handleReviewMatch, roles...))
}

func (s *Server) handleReviewMatches(w http.ResponseWriter, r *http.Request, _ auth.User) {
	matches, err := s.Results.ReviewMatches(r.Context())
	if err != nil {
		s.writeDomainError(w, "review matches", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

func (s *Server) handleReviewMatch(w http.ResponseWriter, r *http.Request, _ auth.User) {
	plays, err := s.Results.ReviewPlays(r.Context(), r.PathValue("key"))
	if err != nil {
		s.writeDomainError(w, "review match", err)
		return
	}
	if len(plays) == 0 {
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("match.no_result"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plays": plays})
}
