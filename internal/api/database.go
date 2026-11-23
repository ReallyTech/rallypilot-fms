package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

// maxRestoreBytes bounds an uploaded backup. A whole event is a few megabytes.
const maxRestoreBytes = 512 << 20

// safetyBackupFolder holds the copies taken before a restore or a clear. It sits
// apart from the per-match backups, which are pruned.
const safetyBackupFolder = "before-changes"

func (s *Server) routeDatabase(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/database/restore", s.requireRole(s.handleRestore, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/database/clear", s.requireRole(s.handleClearLevel, auth.RoleAdmin))
}

// confirmationText is what an admin must type to restore or clear: the event's
// name, or its key when it has no name.
func confirmationText(settings event.Settings) string {
	if name := strings.TrimSpace(settings.Name); name != "" {
		return name
	}
	if settings.EventKey != "" {
		return settings.EventKey
	}
	return messages.New("database.confirm_word").String()
}

// checkConfirmation refuses unless typed matches the event's confirmation text.
func (s *Server) checkConfirmation(w http.ResponseWriter, r *http.Request, typed string) bool {
	settings, err := s.Events.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "confirmation", err)
		return false
	}
	if strings.TrimSpace(typed) != confirmationText(settings) {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid", messages.New("database.name_mismatch"))
		return false
	}
	return true
}

// safetyBackup copies the database before a change that cannot be undone.
func (s *Server) safetyBackup(ctx context.Context, db *sql.DB, reason string) error {
	if s.BackupDir == "" {
		return nil
	}
	name := time.Now().Format("20060102-150405") + "-before-" + reason + ".db"
	return store.Backup(ctx, db, filepath.Join(s.BackupDir, safetyBackupFolder, name))
}

// withFieldCleared runs change once the field is empty, or directly when this
// server has no match flow.
func (s *Server) withFieldCleared(ctx context.Context, change func(context.Context) error) error {
	if s.Flow == nil {
		return change(ctx)
	}
	return s.Flow.WithFieldCleared(ctx, change)
}

// handleRestore replaces the event's data with an uploaded backup, keeping the
// server running. The current data is backed up first, and everyone signs in again.
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request, user auth.User) {
	db, ok := s.DB.(*sql.DB)
	if !ok {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("database.unavailable"))
		return
	}
	if !s.checkConfirmation(w, r, r.URL.Query().Get("confirm")) {
		return
	}
	directory, err := os.MkdirTemp("", "rallypilot-restore-")
	if err != nil {
		s.internalError(w, "restore directory", err)
		return
	}
	defer os.RemoveAll(directory)
	upload := filepath.Join(directory, "upload.db")
	if err := saveUpload(http.MaxBytesReader(w, r.Body, maxRestoreBytes), upload); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "too-large", messages.New("database.backup_too_large"))
			return
		}
		s.internalError(w, "save upload", err)
		return
	}
	notBackup := func(err error) {
		writeErrorProblem(w, http.StatusUnprocessableEntity, "invalid", err)
	}
	// A file that is not a backup is turned away before the field is cleared or a
	// safety backup is taken, so a wrong upload leaves nothing behind.
	if err := store.CheckBackup(r.Context(), upload); err != nil {
		if errors.Is(err, store.ErrNotBackup) {
			notBackup(err)
			return
		}
		s.internalError(w, "check upload", err)
		return
	}

	err = s.withFieldCleared(r.Context(), func(ctx context.Context) error {
		if err := s.safetyBackup(ctx, db, "restore"); err != nil {
			return fmt.Errorf("back up before restoring: %w", err)
		}
		return store.Restore(ctx, db, upload)
	})
	if errors.Is(err, store.ErrNotBackup) {
		notBackup(err)
		return
	}
	if err != nil {
		s.writeDomainError(w, "restore", err)
		return
	}
	s.reloadAfterRestore(r.Context())
	if s.Broadcast != nil {
		s.Broadcast.Reset()
	}
	s.audit(r, user.Username, "database.restore", "")
	w.WriteHeader(http.StatusNoContent)
}

// reloadAfterRestore applies what the restored data changes outside the database.
func (s *Server) reloadAfterRestore(ctx context.Context) {
	if s.AudienceRules != nil {
		if rules, err := s.AudienceRules.Load(ctx); err != nil {
			s.Log.Error("load restored audience rules", "error", err)
		} else if err := s.Presentation.SetAutoSwitch(rules); err != nil {
			s.Log.Warn("restored audience rules are invalid", "error", err)
		}
	}
	if s.FieldDevices != nil {
		devices, err := s.Events.FieldDevices(ctx)
		if err == nil {
			err = s.FieldDevices.Apply(ctx, devices)
		}
		if err != nil {
			s.Log.Error("apply restored field devices", "error", err)
		}
	}
}

func saveUpload(body io.Reader, path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, body); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// clearableLevels are the schedules an admin may clear, as in Cheesy Arena.
var clearableLevels = map[field.MatchType]bool{
	field.MatchPractice: true, field.MatchQualification: true, field.MatchPlayoff: true,
}

// handleClearLevel deletes one level's schedule and results after a backup.
func (s *Server) handleClearLevel(w http.ResponseWriter, r *http.Request, user auth.User) {
	db, ok := s.DB.(*sql.DB)
	if !ok {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("database.unavailable"))
		return
	}
	var body struct {
		Level   field.MatchType `json:"level"`
		Confirm string          `json:"confirm"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !clearableLevels[body.Level] {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid", messages.New("database.invalid_level"))
		return
	}
	if !s.checkConfirmation(w, r, body.Confirm) {
		return
	}
	err := s.withFieldCleared(r.Context(), func(ctx context.Context) error {
		if err := s.safetyBackup(ctx, db, "clear-"+string(body.Level)); err != nil {
			return fmt.Errorf("back up before clearing: %w", err)
		}
		return s.Results.ClearLevel(ctx, body.Level)
	})
	if err != nil {
		s.writeDomainError(w, "clear level", err)
		return
	}
	if s.Broadcast != nil {
		s.Broadcast.Reset()
	}
	s.audit(r, user.Username, "database.clear", string(body.Level))
	w.WriteHeader(http.StatusNoContent)
}
