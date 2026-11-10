package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// An upgrade of an existing database saves a copy first; a new database and an
// up-to-date one do not.
func TestUpgradeBacksUpExistingDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "event.db")
	backups := filepath.Join(dir, "backups", "upgrades")
	first := fstest.MapFS{
		"migrations/0001_teams.sql": {Data: []byte(`CREATE TABLE teams (number INTEGER PRIMARY KEY);`)},
	}
	second := fstest.MapFS{
		"migrations/0001_teams.sql": first["migrations/0001_teams.sql"],
		"migrations/0002_names.sql": {Data: []byte(`ALTER TABLE teams ADD COLUMN name TEXT;`)},
	}

	open := func(files fstest.MapFS) {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := migrate(ctx, db, files, upgradeBackupPath(path)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT OR IGNORE INTO teams (number) VALUES (254)`); err != nil {
			t.Fatal(err)
		}
	}
	countBackups := func() []os.DirEntry {
		t.Helper()
		entries, err := os.ReadDir(backups)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}

	open(first)
	open(first)
	if entries := countBackups(); len(entries) != 0 {
		t.Fatalf("backups without an upgrade: %v", entries)
	}
	open(second)
	entries := countBackups()
	if len(entries) != 1 {
		t.Fatalf("backups after the upgrade: %v", entries)
	}
	if name := entries[0].Name(); filepath.Ext(name) != ".db" || !strings.Contains(name, "before-upgrade-from-0001_teams") {
		t.Errorf("backup name %q", name)
	}

	// The copy is the old schema, holding the old data.
	saved, err := sql.Open("sqlite", filepath.Join(backups, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	var teams int
	if err := saved.QueryRow(`SELECT COUNT(*) FROM teams`).Scan(&teams); err != nil || teams != 1 {
		t.Errorf("teams in the copy: %d %v", teams, err)
	}
	if _, err := saved.Exec(`SELECT name FROM teams`); err == nil {
		t.Error("the copy already has the new column")
	}
}
