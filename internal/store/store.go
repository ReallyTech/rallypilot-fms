// Package store owns the SQLite database and its schema migrations.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Pure-Go driver, so release builds need no CGO.
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// uriEscaper covers the characters SQLite treats specially in a URI filename.
var uriEscaper = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")

// Open opens the database at path and applies any pending migrations.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	// _txlock=immediate takes the write lock at BEGIN, which avoids the
	// SQLITE_BUSY failure of upgrading a read transaction to a write.
	dsn := "file:" + uriEscaper.Replace(filepath.ToSlash(path)) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)" +
		"&_pragma=foreign_keys(ON)&_pragma=synchronous(FULL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := migrate(ctx, db, migrationFiles, upgradeBackupPath(path)); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// upgradeBackupPath names the copy taken before upgrading the database at
// dbPath. Upgrade copies sit apart from the match backups, which are pruned.
func upgradeBackupPath(dbPath string) func(lastApplied string) string {
	return func(lastApplied string) string {
		version := strings.TrimSuffix(filepath.Base(lastApplied), ".sql")
		name := time.Now().Format("20060102-150405") + "-before-upgrade-from-" + version + ".db"
		return filepath.Join(filepath.Dir(dbPath), "backups", "upgrades", name)
	}
}

// migrate applies pending migrations from files. When an existing database is
// about to change, it first saves a copy at backupPath, so a new version that
// turns out bad can be rolled back with the old executable and that copy.
func migrate(ctx context.Context, db *sql.DB, files fs.FS, backupPath func(lastApplied string) string) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		return err
	}
	lastApplied := ""
	pending := false
	for _, name := range names {
		if applied[name] {
			lastApplied = name
		} else {
			pending = true
		}
	}
	if pending && len(applied) > 0 {
		if err := Backup(ctx, db, backupPath(lastApplied)); err != nil {
			return fmt.Errorf("back up before upgrading: %w", err)
		}
	}
	for _, name := range names {
		if err := applyMigration(ctx, db, files, name); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

func appliedMigrations(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		applied[name] = true
	}
	return applied, rows.Err()
}

func applyMigration(ctx context.Context, db *sql.DB, files fs.FS, name string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var applied int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM schema_migrations WHERE name = ?`, name).Scan(&applied); err != nil {
		return err
	}
	if applied > 0 {
		return nil
	}

	script, err := fs.ReadFile(files, name)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, string(script)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)`,
		name, time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}
