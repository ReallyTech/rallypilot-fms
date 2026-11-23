package store

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
)

const englishLabelsMigration = "migrations/0016_english_match_labels.sql"

// A database from before English labels has its stored labels and bracket renamed.
func TestUpgradeRenamesChineseMatchLabels(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "event.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Bring the database up to the migration before the rename.
	before := fstest.MapFS{}
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= englishLabelsMigration {
			continue
		}
		data, err := fs.ReadFile(migrationFiles, name)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = &fstest.MapFile{Data: data}
	}
	if err := migrate(ctx, db, before, upgradeBackupPath(path)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO matches (match_key, match_type, number, label) VALUES
			('pm2', 'practice', 2, '練習 2'),
			('qm12', 'qualification', 12, '資格 12'),
			('sf3m1', 'playoff', 3, 'M3'),
			('f1m2', 'playoff', 15, '決賽-2')`,
		`INSERT INTO playoff_bracket (id, document) VALUES (1, '{"contests":[{"setKey":"f1","label":"決賽"}]}')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	if err := migrate(ctx, db, migrationFiles, upgradeBackupPath(path)); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"pm2": "Practice 2", "qm12": "Qualification 12", "sf3m1": "M3", "f1m2": "Final-2"}
	for key, label := range want {
		var got string
		if err := db.QueryRow(`SELECT label FROM matches WHERE match_key = ?`, key).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != label {
			t.Errorf("%s label = %q, want %q", key, got, label)
		}
	}
	var document string
	if err := db.QueryRow(`SELECT document FROM playoff_bracket`).Scan(&document); err != nil {
		t.Fatal(err)
	}
	if want := `{"contests":[{"setKey":"f1","label":"Final"}]}`; document != want {
		t.Errorf("bracket = %s, want %s", document, want)
	}
}
