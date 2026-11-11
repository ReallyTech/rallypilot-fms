package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestRestoreReplacesTheDataInPlace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := Open(ctx, filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`INSERT INTO teams (number, name) VALUES (254, 'Poofs')`,
		`INSERT INTO matches (match_key, match_type, number, label) VALUES ('qm1', 'qualification', 1, 'Q1')`,
		`INSERT INTO schedule_activation (match_type, active) VALUES ('qualification', 1)
			ON CONFLICT (match_type) DO UPDATE SET active = 1`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	backup := filepath.Join(dir, "backup.db")
	if err := Backup(ctx, db, backup); err != nil {
		t.Fatal(err)
	}

	// The event moves on after the backup.
	for _, statement := range []string{
		`INSERT INTO teams (number, name) VALUES (1678, 'Citrus')`,
		`DELETE FROM matches`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := Restore(ctx, db, backup); err != nil {
		t.Fatal(err)
	}
	if teams, matches := countRows(t, db, "teams"), countRows(t, db, "matches"); teams != 1 || matches != 1 {
		t.Fatalf("after restore: %d teams, %d matches", teams, matches)
	}
	var active bool
	if err := db.QueryRow(`SELECT active FROM schedule_activation WHERE match_type = 'qualification'`).Scan(&active); err != nil || !active {
		t.Fatalf("qualification activation = %v, %v", active, err)
	}
	// The live database still enforces its foreign keys afterwards.
	if _, err := db.Exec(`INSERT INTO match_results (match_key, play_number, status, score, teams, surrogates)
		VALUES ('missing', 1, 'committed', '{}', '[]', '[]')`); err == nil {
		t.Fatal("foreign keys are off after restore")
	}
}

func TestRestoreRefusesOtherFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := Open(ctx, filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO teams (number, name) VALUES (254, 'Poofs')`); err != nil {
		t.Fatal(err)
	}

	text := filepath.Join(dir, "notes.db")
	if err := os.WriteFile(text, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.db")
	plain, err := sql.Open("sqlite", other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.Exec(`CREATE TABLE things (id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	plain.Close()
	newer := filepath.Join(dir, "newer.db")
	if err := Backup(ctx, db, newer); err != nil {
		t.Fatal(err)
	}
	future, err := sql.Open("sqlite", newer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := future.Exec(`INSERT INTO schema_migrations VALUES ('migrations/9999_future.sql', 0)`); err != nil {
		t.Fatal(err)
	}
	future.Close()

	for _, path := range []string{text, other, newer} {
		if err := Restore(ctx, db, path); !errors.Is(err, ErrNotBackup) {
			t.Errorf("%s: %v", filepath.Base(path), err)
		}
	}
	if teams := countRows(t, db, "teams"); teams != 1 {
		t.Fatalf("a refused restore changed the data: %d teams", teams)
	}
}
