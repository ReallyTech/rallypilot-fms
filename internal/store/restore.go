package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNotBackup marks a file that is not a RallyPilot database this version can use.
var ErrNotBackup = errors.New("not a RallyPilot backup")

// firstMigration is applied to every RallyPilot database.
const firstMigration = "migrations/0001_init.sql"

// Restore replaces the data in db with that of the backup at backupPath, while
// db stays open for everything else. The backup is first brought up to this
// version's schema, so it is changed in place; pass a copy. Rows are copied
// table by table in one transaction, so a failure leaves db as it was. Every
// session is dropped, since the restored accounts may differ.
func Restore(ctx context.Context, db *sql.DB, backupPath string) error {
	if err := CheckBackup(ctx, backupPath); err != nil {
		return err
	}
	upgraded, err := Open(ctx, backupPath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotBackup, err)
	}
	if err := upgraded.Close(); err != nil {
		return err
	}

	// ATTACH and the foreign key switch belong to one connection.
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys = ON`)
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS restored`, backupPath); err != nil {
		return fmt.Errorf("open backup: %w", err)
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `DETACH DATABASE restored`)

	tables, err := tableNames(ctx, conn)
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range tables {
		if err := copyTable(ctx, tx, table); err != nil {
			return fmt.Errorf("restore %s: %w", table, err)
		}
	}
	// Copying matches fires the triggers that keep schedule activation in step,
	// so the backup's own activation is copied again last.
	if err := copyTable(ctx, tx, "schedule_activation"); err != nil {
		return fmt.Errorf("restore schedule_activation: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return err
	}
	return tx.Commit()
}

// CheckBackup refuses files that are not RallyPilot databases, or that come from
// a newer version, before anything is changed.
func CheckBackup(ctx context.Context, path string) error {
	source, err := sql.Open("sqlite", "file:"+uriEscaper.Replace(filepath.ToSlash(path))+"?mode=ro")
	if err != nil {
		return err
	}
	defer source.Close()
	applied, err := appliedMigrations(ctx, source)
	if err != nil || !applied[firstMigration] {
		return messages.Wrap(ErrNotBackup, "database.not_backup")
	}
	known, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return err
	}
	for name := range applied {
		if !slices.Contains(known, name) {
			return messages.Wrap(ErrNotBackup, "database.newer_backup", "migration", strings.TrimPrefix(name, "migrations/"))
		}
	}
	return nil
}

func tableNames(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT name FROM main.sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// copyTable replaces a table's rows with the backup's, column by column.
func copyTable(ctx context.Context, tx *sql.Tx, table string) error {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM pragma_table_info(?, 'main')`, table)
	if err != nil {
		return err
	}
	var columns []string
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			rows.Close()
			return err
		}
		columns = append(columns, `"`+column+`"`)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	list := strings.Join(columns, ", ")
	quoted := `"` + table + `"`
	if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+quoted); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO main.`+quoted+` (`+list+`) SELECT `+list+` FROM restored.`+quoted)
	return err
}
