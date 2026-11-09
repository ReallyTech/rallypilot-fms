// Package displays owns persistent operator-named screen configurations.
package displays

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
)

// ErrInvalid indicates an invalid screen configuration.
var ErrInvalid = errors.New("顯示器設定無效")
var slug = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
var color = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

// Display is a persistent screen with an operator-selected identity.
type Display struct {
	ID     string            `json:"id"`
	Label  string            `json:"label"`
	Type   string            `json:"type"`
	Params map[string]string `json:"params"`
}

// Validate bounds all public URL inputs.
func Validate(display Display) error {
	if !slug.MatchString(display.ID) || len(display.Label) > 100 {
		return ErrInvalid
	}
	switch display.Type {
	case "audience", "wall", "announcer", "queueing", "rankings", "bracket", "field_monitor", "station", "lower_third", "sponsors":
	default:
		return ErrInvalid
	}
	for name, value := range display.Params {
		switch name {
		case "background":
			if !color.MatchString(value) {
				return ErrInvalid
			}
		case "sound", "reversed":
			if value != "1" && value != "0" {
				return ErrInvalid
			}
		case "station":
			if !regexp.MustCompile(`^[RB][1-3]$`).MatchString(value) {
				return ErrInvalid
			}
		case "seconds":
			seconds, err := strconv.Atoi(value)
			if err != nil || seconds < 1 || seconds > 3600 {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

// Store uses the event database; records are removed only by Delete.
type Store struct{ Database *sql.DB }

// List includes offline managed displays.
func (store Store) List(ctx context.Context) ([]Display, error) {
	rows, err := store.Database.QueryContext(ctx, "SELECT id,label,type,params FROM displays ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Display{}
	for rows.Next() {
		var display Display
		var params string
		if err = rows.Scan(&display.ID, &display.Label, &display.Type, &params); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(params), &display.Params); err != nil {
			return nil, err
		}
		list = append(list, display)
	}
	return list, rows.Err()
}

// Save validates before persisting a configuration.
func (store Store) Save(ctx context.Context, display Display) error {
	if err := Validate(display); err != nil {
		return err
	}
	params, err := json.Marshal(display.Params)
	if err != nil {
		return err
	}
	_, err = store.Database.ExecContext(ctx, `INSERT INTO displays(id,label,type,params) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET label=excluded.label,type=excluded.type,params=excluded.params`, display.ID, display.Label, display.Type, string(params))
	return err
}

// Resolve trusts the database and recreates a missing record from its URL.
func (store Store) Resolve(ctx context.Context, display Display) (Display, error) {
	var saved Display
	var params string
	err := store.Database.QueryRowContext(ctx, "SELECT id,label,type,params FROM displays WHERE id=?", display.ID).Scan(&saved.ID, &saved.Label, &saved.Type, &params)
	if err == nil {
		err = json.Unmarshal([]byte(params), &saved.Params)
		return saved, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return saved, err
	}
	return display, store.Save(ctx, display)
}

// Delete explicitly removes the named record.
func (store Store) Delete(ctx context.Context, id string) error {
	_, err := store.Database.ExecContext(ctx, "DELETE FROM displays WHERE id=?", id)
	return err
}
