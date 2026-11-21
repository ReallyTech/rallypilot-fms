package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func execAll(t *testing.T, db *sql.DB, statements ...string) {
	t.Helper()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func rowCount(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(query).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestClearLevelNeedsTheEventNameAndKeepsOtherLevels(t *testing.T) {
	h := newHarness(t)
	h.server.BackupDir = t.TempDir()
	db := h.server.DB.(*sql.DB)
	execAll(t, db,
		`UPDATE event_settings SET name = '2026 測試賽'`,
		`INSERT INTO teams (number, name) VALUES (254, 'Poofs')`,
		`INSERT INTO matches (match_key, match_type, number, label) VALUES
			('p1', 'practice', 1, 'P1'), ('qm1', 'qualification', 1, 'Q1')`,
		`INSERT INTO match_results (match_key, play_number, status, score, teams, surrogates)
			VALUES ('qm1', 1, 'committed', '{}', '[]', '[]')`,
		`INSERT INTO rankings (team, rank, document) VALUES (254, 1, '{}')`,
	)
	client := h.login(t, "root")
	if status, _ := h.do(t, client, http.MethodPost, "/api/v1/database/clear",
		`{"level":"qualification","confirm":"wrong"}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("wrong name: %d", status)
	}
	if status, _ := h.do(t, client, http.MethodPost, "/api/v1/database/clear",
		`{"level":"test","confirm":"2026 測試賽"}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("test level: %d", status)
	}
	if status, body := h.do(t, client, http.MethodPost, "/api/v1/database/clear",
		`{"level":"qualification","confirm":" 2026 測試賽 "}`); status != http.StatusNoContent {
		t.Fatalf("clear %d %s", status, body)
	}
	if left := rowCount(t, db, `SELECT COUNT(*) FROM matches`); left != 1 {
		t.Fatalf("%d matches left, want only practice", left)
	}
	if results, rankings := rowCount(t, db, `SELECT COUNT(*) FROM match_results`),
		rowCount(t, db, `SELECT COUNT(*) FROM rankings`); results != 0 || rankings != 0 {
		t.Fatalf("left %d results and %d rankings", results, rankings)
	}
	backups, _ := filepath.Glob(filepath.Join(h.server.BackupDir, safetyBackupFolder, "*-before-clear-qualification.db"))
	if len(backups) != 1 {
		t.Fatalf("safety backups: %v", backups)
	}
	referee := h.login(t, "referee")
	if status, _ := h.do(t, referee, http.MethodPost, "/api/v1/database/clear",
		`{"level":"practice","confirm":"2026 測試賽"}`); status != http.StatusForbidden {
		t.Fatalf("referee clear: %d", status)
	}
}

func TestRestoreReplacesDataAndSignsEveryoneOut(t *testing.T) {
	h := newHarness(t)
	h.server.BackupDir = t.TempDir()
	db := h.server.DB.(*sql.DB)
	execAll(t, db, `UPDATE event_settings SET event_key = '2026demo'`,
		`INSERT INTO teams (number, name) VALUES (254, 'Poofs')`)
	backup := filepath.Join(t.TempDir(), "event.db")
	if err := store.Backup(context.Background(), db, backup); err != nil {
		t.Fatal(err)
	}
	execAll(t, db, `INSERT INTO teams (number, name) VALUES (1678, 'Citrus')`)
	data, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}

	client := h.login(t, "root")
	// A nil upload sends the backup.
	restore := func(confirm string, upload []byte) int {
		if upload == nil {
			upload = data
		}
		request, err := http.NewRequest(http.MethodPost,
			h.url+"/api/v1/database/restore?confirm="+url.QueryEscape(confirm), bytes.NewReader(upload))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/octet-stream")
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	if status := restore("2026other", nil); status != http.StatusUnprocessableEntity {
		t.Fatalf("wrong key: %d", status)
	}
	if status := restore("2026demo", []byte("not a database")); status != http.StatusUnprocessableEntity {
		t.Fatalf("junk file: %d", status)
	}
	safetyBackups := func() []string {
		found, _ := filepath.Glob(filepath.Join(h.server.BackupDir, safetyBackupFolder, "*-before-restore.db"))
		return found
	}
	if rejected := safetyBackups(); len(rejected) != 0 {
		t.Fatalf("a rejected upload left safety backups: %v", rejected)
	}
	if status := restore("2026demo", nil); status != http.StatusNoContent {
		t.Fatalf("restore: %d", status)
	}
	if teams := rowCount(t, db, `SELECT COUNT(*) FROM teams`); teams != 1 {
		t.Fatalf("%d teams after restore", teams)
	}
	if status, _ := h.do(t, client, http.MethodGet, "/api/v1/auth/me", ""); status != http.StatusUnauthorized {
		t.Fatalf("session after restore: %d", status)
	}
	if backups := safetyBackups(); len(backups) != 1 {
		t.Fatalf("safety backups: %v", backups)
	}
}

func TestSystemInfoReportsTheDataFolder(t *testing.T) {
	h := newHarness(t)
	dataDir := t.TempDir()
	h.server.DataDir = dataDir
	h.server.BackupDir = filepath.Join(dataDir, "backups")
	h.server.FieldAddress = "10.0.100.5"
	if err := os.WriteFile(filepath.Join(dataDir, "rallypilot.db"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(h.server.BackupDir, "upgrades"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.server.BackupDir, "upgrades", "old.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	client := h.login(t, "root")
	status, body := h.do(t, client, http.MethodGet, "/api/v1/system", "")
	if status != http.StatusOK {
		t.Fatalf("system %d %s", status, body)
	}
	var info systemInfo
	if err := json.Unmarshal([]byte(body), &info); err != nil {
		t.Fatal(err)
	}
	if info.DatabaseBytes != 4096 || info.FieldAddress != "10.0.100.5" || info.FreeDiskBytes == 0 ||
		info.LastBackup == nil || info.LastBackup.Name != filepath.Join("upgrades", "old.db") {
		t.Errorf("system info %s", body)
	}
	referee := h.login(t, "referee")
	if status, _ := h.do(t, referee, http.MethodGet, "/api/v1/system", ""); status != http.StatusForbidden {
		t.Fatalf("referee: %d", status)
	}
}
