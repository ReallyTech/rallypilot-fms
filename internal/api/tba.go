package api

import (
	"net/http"
	"strconv"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/tbaimport"
)

func (s *Server) routeTBA(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/teams/import-tba", s.requireRole(s.handleTBAImport, auth.RoleAdmin))
	mux.HandleFunc("GET /api/v1/teams/{number}/avatar", s.handleTBAAvatar)
}
func (s *Server) tbaAvailable(w http.ResponseWriter) bool {
	if s.TBAImport == nil {
		writeProblem(w, 503, "unavailable", messages.New("tba.import_unavailable"))
		return false
	}
	return true
}
func (s *Server) handleTBAImport(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.tbaAvailable(w) {
		return
	}
	var options tbaimport.ImportOptions
	if !decodeJSON(w, r, &options) {
		return
	}
	teams, err := s.TBAImport.Import(r.Context(), options)
	s.audit(r, user.Username, "teams.tba_import", "")
	if err != nil {
		s.writeDomainError(w, "TBA import", err)
		return
	}
	writeJSON(w, 200, map[string]any{"teams": teams})
}
func (s *Server) handleTBAAvatar(w http.ResponseWriter, r *http.Request) {
	if !s.tbaAvailable(w) {
		return
	}
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || number <= 0 {
		writeProblem(w, 404, "not-found", messages.New("tba.avatar_not_found"))
		return
	}
	data, err := s.TBAImport.Avatar(r.Context(), number)
	if err != nil {
		s.writeDomainError(w, "team avatar", err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=300")
	_, _ = w.Write(data)
}
