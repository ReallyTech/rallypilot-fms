package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// partialSuffix marks a backup still being written.
const partialSuffix = ".partial"

// Backup writes a consistent copy of the database to path. VACUUM INTO is safe
// while other connections keep working, unlike copying the file. The copy only
// takes its final name once complete, so a crash midway can never leave a file
// that looks like a good backup.
func Backup(ctx context.Context, db *sql.DB, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	partial := path + partialSuffix
	// VACUUM INTO refuses an existing file, and one here is left from a crash.
	if err := os.Remove(partial); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove old partial backup: %w", err)
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, partial); err != nil {
		_ = os.Remove(partial)
		return fmt.Errorf("back up database: %w", err)
	}
	if err := os.Rename(partial, path); err != nil {
		_ = os.Remove(partial)
		return fmt.Errorf("finish backup: %w", err)
	}
	return nil
}

// PruneBackups keeps only the newest keep files in dir, judged by name, since
// backup names start with a timestamp.
func PruneBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && !strings.HasSuffix(entry.Name(), partialSuffix) {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}
