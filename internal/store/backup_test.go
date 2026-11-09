package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBackupIsCompleteAndUsable(t *testing.T) {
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

	backupDir := filepath.Join(dir, "backups")
	path := filepath.Join(backupDir, "copy.db")
	// A crash during an earlier backup leaves this behind.
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+partialSuffix, []byte("torn"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Backup(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + partialSuffix); !os.IsNotExist(err) {
		t.Errorf("partial file left behind: %v", err)
	}
	copied, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	var teams int
	if err := copied.QueryRow(`SELECT COUNT(*) FROM teams`).Scan(&teams); err != nil {
		t.Fatal(err)
	}
	if teams != 1 {
		t.Errorf("backup holds %d teams", teams)
	}
}

func TestFailedBackupLeavesNoFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := Open(ctx, filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	path := filepath.Join(dir, "backups", "copy.db")
	if err := Backup(cancelled, db, path); err == nil {
		t.Fatal("a cancelled backup should fail")
	}
	for _, name := range []string{path, path + partialSuffix} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Errorf("%s exists after a failed backup", name)
		}
	}
}

func TestPruneKeepsNewestAndIgnoresPartial(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"1.db", "2.db", "3.db", "4.db" + partialSuffix} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := PruneBackups(dir, 2); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"2.db", "3.db", "4.db" + partialSuffix}; !slices.Equal(names, want) {
		t.Errorf("left %v, want %v", names, want)
	}
}
