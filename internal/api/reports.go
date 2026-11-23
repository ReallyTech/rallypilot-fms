package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/reports"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

// csvOnlyReports have no print view.
var csvOnlyReports = map[string]bool{reports.NameScoreEdits: true, reports.NameWPAKeys: true}

// staffReports are for match operations staff, not referees.
var staffReports = map[string]bool{
	reports.NameCycleQualification: true,
	reports.NameCyclePlayoff:       true,
	reports.NameAwards:             true,
	reports.NameScoreEdits:         true,
}

func (s *Server) routeReports(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/reports/{name}", s.requireRole(s.handleReport,
		auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper, auth.RoleHeadRef, auth.RoleReferee))
	mux.HandleFunc("GET /api/v1/backup", s.requireRole(s.handleBackup, auth.RoleAdmin))
}

// handleReport serves a report as JSON for the print page, or as CSV when the
// name ends in ".csv".
func (s *Server) handleReport(w http.ResponseWriter, r *http.Request, user auth.User) {
	w.Header().Set("Cache-Control", "no-store")
	name := r.PathValue("name")
	asCSV := strings.HasSuffix(name, ".csv")
	name = strings.TrimSuffix(name, ".csv")
	if !reports.Known(name) || (!asCSV && csvOnlyReports[name]) {
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("report.not_found"))
		return
	}
	allowed := user.Can(auth.RoleFTA, auth.RoleScorekeeper) || !staffReports[name]
	if name == reports.NameWPAKeys {
		allowed = user.Can(auth.RoleFTA)
	}
	if !allowed {
		writeProblem(w, http.StatusForbidden, "forbidden", messages.New("report.forbidden"))
		return
	}
	db, ok := s.DB.(*sql.DB)
	if !ok {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("database.unavailable"))
		return
	}
	report, err := reports.New(db).Build(r.Context(), name)
	if err != nil {
		s.writeDomainError(w, "report", err)
		return
	}
	if !asCSV {
		writeJSON(w, http.StatusOK, report)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="%s-%s.csv"`, safeFileName(report.EventKey, "rallypilot"), name))
	if name == reports.NameWPAKeys {
		s.audit(r, user.Username, "teams.wpa_keys_exported", "")
	}
	if err := reports.WriteCSV(w, report, name == reports.NameWPAKeys); err != nil {
		s.Log.Warn("write report csv", "report", name, "error", err)
	}
}

// safeFileName keeps only characters that are safe in a download file name.
func safeFileName(text, fallback string) string {
	var kept strings.Builder
	for _, character := range text {
		letter := character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z'
		digit := character >= '0' && character <= '9'
		if letter || digit || character == '-' || character == '_' {
			kept.WriteRune(character)
		}
	}
	if kept.Len() == 0 {
		return fallback
	}
	return kept.String()
}

// handleBackup downloads a consistent copy of the database. It holds password
// hashes and WPA keys, so it is for admins only and audited.
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request, user auth.User) {
	w.Header().Set("Cache-Control", "no-store")
	db, ok := s.DB.(*sql.DB)
	if !ok {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("database.unavailable"))
		return
	}
	directory, err := os.MkdirTemp("", "rallypilot-backup-")
	if err != nil {
		s.internalError(w, "backup directory", err)
		return
	}
	defer os.RemoveAll(directory)
	path := filepath.Join(directory, "backup.db")
	if err := store.Backup(r.Context(), db, path); err != nil {
		s.internalError(w, "backup", err)
		return
	}
	settings, err := event.GetSettings(r.Context(), db)
	if err != nil {
		s.writeDomainError(w, "backup settings", err)
		return
	}
	fileName := fmt.Sprintf("rallypilot-%s-%s.db", safeFileName(settings.EventKey, "event"),
		time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	s.audit(r, user.Username, "event.backup_downloaded", "")
	http.ServeFile(w, r, path)
}
