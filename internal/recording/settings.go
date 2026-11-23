// Package recording records each match with OBS Studio: a cover at the start,
// the match from its first second, and the posted result at the end.
package recording

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// The canvas every FMS display is drawn for.
const (
	CanvasWidth  = 1920
	CanvasHeight = 1080
)

// Bounds on what the settings accept.
const (
	maxCoverSeconds     = 10
	maxStopDelaySeconds = 60
	maxHostLength       = 253
)

// Settings say where OBS is and how matches are recorded.
type Settings struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Password string `json:"password"`
	// CoverSeconds is how long the cover shows at the start of each recording.
	CoverSeconds int `json:"coverSeconds"`
	// StopDelaySeconds keeps recording after the result is posted, so the posted
	// score is in the video.
	StopDelaySeconds int `json:"stopDelaySeconds"`
	// FPS is the frame rate the canvas check suggests: 30 or 60.
	FPS int `json:"fps"`
}

// Check reports settings that cannot work.
func (s Settings) Check() error {
	if s.Enabled && s.Host == "" {
		return messages.Wrap(event.ErrInvalid, "recording.host_missing")
	}
	if len(s.Host) > maxHostLength || strings.ContainsAny(s.Host, "/ ") {
		return messages.Wrap(event.ErrInvalid, "recording.host_invalid")
	}
	if s.Port < 1 || s.Port > 65535 {
		return messages.Wrap(event.ErrInvalid, "recording.port_invalid")
	}
	if s.CoverSeconds < 1 || s.CoverSeconds > maxCoverSeconds {
		return messages.Wrap(event.ErrInvalid, "recording.cover_seconds", "max", maxCoverSeconds)
	}
	if s.StopDelaySeconds < 0 || s.StopDelaySeconds > maxStopDelaySeconds {
		return messages.Wrap(event.ErrInvalid, "recording.stop_delay", "max", maxStopDelaySeconds)
	}
	if s.FPS != 30 && s.FPS != 60 {
		return messages.Wrap(event.ErrInvalid, "recording.fps_invalid")
	}
	return nil
}

func (s *Settings) normalize() {
	s.Host = strings.TrimSpace(s.Host)
}

// LoadSettings reads the recording settings.
func LoadSettings(ctx context.Context, q event.Querier) (Settings, error) {
	var text string
	if err := q.QueryRowContext(ctx, `SELECT settings FROM recording_settings WHERE id = 1`).Scan(&text); err != nil {
		return Settings{}, err
	}
	var settings Settings
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		return Settings{}, fmt.Errorf("recording settings: %w", err)
	}
	return settings, nil
}

// SaveSettings replaces the recording settings.
func SaveSettings(ctx context.Context, db *sql.DB, settings Settings) error {
	settings.normalize()
	if err := settings.Check(); err != nil {
		return err
	}
	text, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE recording_settings SET settings = ? WHERE id = 1`, string(text))
	return err
}

// File is one match recording OBS saved.
type File struct {
	MatchKey  string `json:"matchKey"`
	Play      int    `json:"play"`
	Label     string `json:"label"`
	Path      string `json:"path"`
	StoppedAt int64  `json:"stoppedAt"`
}

// recentFiles is how many recordings the settings page lists.
const recentFiles = 20

// ListFiles returns the latest recordings, newest first.
func ListFiles(ctx context.Context, q event.Querier) ([]File, error) {
	rows, err := q.QueryContext(ctx, `SELECT match_key, play, label, path, stopped_at FROM recordings
		ORDER BY id DESC LIMIT ?`, recentFiles)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []File{}
	for rows.Next() {
		var file File
		if err := rows.Scan(&file.MatchKey, &file.Play, &file.Label, &file.Path, &file.StoppedAt); err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, rows.Err()
}
