package nexus

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// eventCodePattern matches a Nexus event code, such as 2026casf or demo1234.
var eventCodePattern = regexp.MustCompile(`^[a-z0-9]{2,32}$`)

// Settings say which Nexus event FMS works with and what it does there.
type Settings struct {
	Enabled bool `json:"enabled"`
	// EventCode is the event's key in Nexus, usually the TBA event code.
	EventCode string `json:"eventCode"`
	// APIKey reads lineups, announcements and pits; each person gets one from
	// frc.nexus/api.
	APIKey string `json:"apiKey"`
	// AutoQueue sends match and break events, with the key Nexus hands out for
	// this event.
	AutoQueue    bool   `json:"autoQueue"`
	AutoQueueKey string `json:"autoQueueKey"`
	// Lineups applies practice and playoff lineups entered in Nexus.
	Lineups bool `json:"lineups"`
}

// Check reports settings that cannot work.
func (s Settings) Check() error {
	if !s.Enabled {
		return nil
	}
	if !eventCodePattern.MatchString(s.EventCode) {
		return messages.Wrap(event.ErrInvalid, "nexus.event_code_invalid")
	}
	if s.AutoQueue && s.AutoQueueKey == "" {
		return messages.Wrap(event.ErrInvalid, "nexus.auto_queue_key_missing")
	}
	if s.Lineups && s.APIKey == "" {
		return messages.Wrap(event.ErrInvalid, "nexus.api_key_missing")
	}
	return nil
}

func (s *Settings) normalize() {
	s.EventCode = strings.ToLower(strings.TrimSpace(s.EventCode))
	s.APIKey = strings.TrimSpace(s.APIKey)
	s.AutoQueueKey = strings.TrimSpace(s.AutoQueueKey)
}

// reads reports whether FMS reads from Nexus with these settings.
func (s Settings) reads() bool {
	return s.Enabled && s.APIKey != "" && s.EventCode != ""
}

// LoadSettings reads the Nexus settings.
func LoadSettings(ctx context.Context, q event.Querier) (Settings, error) {
	var text string
	if err := q.QueryRowContext(ctx, `SELECT settings FROM nexus_settings WHERE id = 1`).Scan(&text); err != nil {
		return Settings{}, err
	}
	var settings Settings
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		return Settings{}, fmt.Errorf("nexus settings: %w", err)
	}
	return settings, nil
}

// SaveSettings replaces the Nexus settings.
func SaveSettings(ctx context.Context, db *sql.DB, settings Settings) error {
	settings.normalize()
	if err := settings.Check(); err != nil {
		return err
	}
	text, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE nexus_settings SET settings = ? WHERE id = 1`, string(text))
	return err
}
