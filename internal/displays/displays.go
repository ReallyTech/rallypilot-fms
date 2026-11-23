// Package displays keeps operator-named screens and tracks the browsers showing them.
// A display's identity is the name an operator chose, never a generated number, so a
// restart or a replaced device can never make one screen take on another's settings.
package displays

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"regexp"
	"slices"
	"strconv"
)

const (
	maxLabelLength = 100
	maxSeconds     = 3600
	// maxStored bounds what login-free connections can create through URL healing.
	maxStored = 256
)

// ErrInvalid indicates an invalid screen configuration.
var ErrInvalid = errors.New(messages.New("display.invalid_settings").String())

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
	colorPattern   = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)
	stationPattern = regexp.MustCompile(`^[RB][1-3]$`)
)

// Types lists every screen a display can show.
var Types = []string{
	"audience", "wall", "announcer", "queueing", "rankings", "bracket",
	"field_monitor", "station", "lower_third", "sponsors", "cover",
}

// Display is a screen with an operator-chosen identity.
type Display struct {
	ID     string            `json:"id"`
	Label  string            `json:"label"`
	Type   string            `json:"type"`
	Params map[string]string `json:"params"`
}

// Validate bounds everything that can arrive from a URL without a login.
func Validate(display Display) error {
	if !idPattern.MatchString(display.ID) || len(display.Label) > maxLabelLength {
		return ErrInvalid
	}
	if !slices.Contains(Types, display.Type) {
		return ErrInvalid
	}
	return validateParams(display.Params)
}

func validateParams(params map[string]string) error {
	for name, value := range params {
		switch name {
		case "background":
			// transparent is for a browser source laid over video, as in OBS.
			if value != "transparent" && !colorPattern.MatchString(value) {
				return ErrInvalid
			}
		case "sound", "reversed":
			if value != "1" && value != "0" {
				return ErrInvalid
			}
		case "station":
			if !stationPattern.MatchString(value) {
				return ErrInvalid
			}
		case "seconds":
			seconds, err := strconv.Atoi(value)
			if err != nil || seconds < 1 || seconds > maxSeconds {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

// Store keeps configurations in the event database. Only Delete removes one.
type Store struct {
	Database *sql.DB
}

// List returns every stored display, online or not.
func (s Store) List(ctx context.Context) ([]Display, error) {
	rows, err := s.Database.QueryContext(ctx, `SELECT id, label, type, params FROM displays ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Display{}
	for rows.Next() {
		var display Display
		var params string
		if err := rows.Scan(&display.ID, &display.Label, &display.Type, &params); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(params), &display.Params); err != nil {
			return nil, fmt.Errorf("display %s params: %w", display.ID, err)
		}
		list = append(list, display)
	}
	return list, rows.Err()
}

// Save validates and stores a configuration.
func (s Store) Save(ctx context.Context, display Display) error {
	if err := Validate(display); err != nil {
		return err
	}
	if display.Params == nil {
		display.Params = map[string]string{}
	}
	params, err := json.Marshal(display.Params)
	if err != nil {
		return err
	}
	_, err = s.Database.ExecContext(ctx, `INSERT INTO displays (id, label, type, params) VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET label = excluded.label, type = excluded.type, params = excluded.params`,
		display.ID, display.Label, display.Type, string(params))
	return err
}

// Resolve returns what a connecting display should show. The database wins. With no
// record, a URL that names a type recreates it, so losing the database heals itself;
// one that names no type stays unconfigured and waits to be paired.
func (s Store) Resolve(ctx context.Context, requested Display) (Display, error) {
	var saved Display
	var params string
	err := s.Database.QueryRowContext(ctx, `SELECT id, label, type, params FROM displays WHERE id = ?`, requested.ID).
		Scan(&saved.ID, &saved.Label, &saved.Type, &params)
	if err == nil {
		err = json.Unmarshal([]byte(params), &saved.Params)
		return saved, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Display{}, err
	}
	if requested.Type == "" {
		if !idPattern.MatchString(requested.ID) {
			return Display{}, ErrInvalid
		}
		return requested, nil
	}
	var stored int
	if err := s.Database.QueryRowContext(ctx, `SELECT COUNT(*) FROM displays`).Scan(&stored); err != nil {
		return Display{}, err
	}
	if stored >= maxStored {
		return Display{}, ErrInvalid
	}
	return requested, s.Save(ctx, requested)
}

// Delete removes a stored display.
func (s Store) Delete(ctx context.Context, id string) error {
	_, err := s.Database.ExecContext(ctx, `DELETE FROM displays WHERE id = ?`, id)
	return err
}
