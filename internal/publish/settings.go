package publish

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// Target names, which are also the keys of publish_targets rows.
const (
	TargetScoreboard = "scoreboard"
	TargetTBA        = "tba"
)

// Settings say where results are published. Secrets are stored as given, because
// requests must be signed with them, and never sent back out by the API.
type Settings struct {
	Scoreboard ScoreboardSettings `json:"scoreboard"`
	TBA        TBASettings        `json:"tba"`
}

// ScoreboardSettings connect to a Scoreboard results site.
type ScoreboardSettings struct {
	Enabled bool `json:"enabled"`
	// BaseURL is the site root, such as http://192.168.41.2:3020.
	BaseURL  string `json:"baseUrl"`
	EventKey string `json:"eventKey"`
	KeyID    string `json:"keyId"`
	Secret   string `json:"secret"`
}

// TBASettings connect to The Blue Alliance. ReadKey is the person's own Read API
// key, used to import team details; the trusted write credentials come from TBA
// for one event and are only needed to publish.
type TBASettings struct {
	// Enabled turns on publishing; importing only needs ReadKey.
	Enabled    bool   `json:"enabled"`
	EventCode  string `json:"eventCode"`
	AuthID     string `json:"authId"`
	AuthSecret string `json:"authSecret"`
	ReadKey    string `json:"readKey"`
}

// Check reports settings that cannot work.
func (s Settings) Check() error {
	if s.Scoreboard.Enabled {
		if err := checkBaseURL(s.Scoreboard.BaseURL); err != nil {
			return err
		}
		if s.Scoreboard.EventKey == "" || s.Scoreboard.KeyID == "" || s.Scoreboard.Secret == "" {
			return messages.Wrap(event.ErrInvalid, "publish.scoreboard_settings")
		}
	}
	if s.TBA.Enabled && (s.TBA.EventCode == "" || s.TBA.AuthID == "" || s.TBA.AuthSecret == "") {
		return messages.Wrap(event.ErrInvalid, "publish.tba_settings")
	}
	return nil
}

func checkBaseURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return messages.Wrap(event.ErrInvalid, "publish.scoreboard_url")
	}
	return nil
}

// normalize trims what people paste.
func (s *Settings) normalize() {
	s.Scoreboard.BaseURL = strings.TrimRight(strings.TrimSpace(s.Scoreboard.BaseURL), "/")
	s.Scoreboard.EventKey = strings.TrimSpace(s.Scoreboard.EventKey)
	s.Scoreboard.KeyID = strings.TrimSpace(s.Scoreboard.KeyID)
	s.Scoreboard.Secret = strings.TrimSpace(s.Scoreboard.Secret)
	s.TBA.EventCode = strings.ToLower(strings.TrimSpace(s.TBA.EventCode))
	s.TBA.AuthID = strings.TrimSpace(s.TBA.AuthID)
	s.TBA.AuthSecret = strings.TrimSpace(s.TBA.AuthSecret)
	s.TBA.ReadKey = strings.TrimSpace(s.TBA.ReadKey)
}

// LoadSettings reads the publishing settings.
func LoadSettings(ctx context.Context, q event.Querier) (Settings, error) {
	var text string
	if err := q.QueryRowContext(ctx, `SELECT settings FROM publish_settings WHERE id = 1`).Scan(&text); err != nil {
		return Settings{}, err
	}
	var settings Settings
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		return Settings{}, fmt.Errorf("publish settings: %w", err)
	}
	return settings, nil
}

// SaveSettings replaces the publishing settings.
func SaveSettings(ctx context.Context, db *sql.DB, settings Settings) error {
	settings.normalize()
	if err := settings.Check(); err != nil {
		return err
	}
	text, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE publish_settings SET settings = ? WHERE id = 1`, string(text))
	return err
}
