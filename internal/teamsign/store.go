// Package teamsign pairs and manages the team signs at the driver stations: each
// is a ReallyBox board whose agent connects to FMS, reports its state and its
// stop buttons, and takes its station, brightness and screen from FMS.
package teamsign

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// ErrUnknown means a token or sign id FMS does not know.
var ErrUnknown = errors.New("unknown team sign")

const (
	maxNameLength = 40
	tokenBytes    = 32
	idBytes       = 8
)

// Sign is a paired team sign. Station is empty while it is not assigned.
type Sign struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Station   string `json:"station"`
	DeviceID  string `json:"deviceId"`
	CreatedAt int64  `json:"createdAt"`
	tokenHash []byte
}

// Store keeps paired signs in the event database.
type Store struct {
	Database *sql.DB
}

func randomHex(size int) (string, error) {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// checkStation accepts a station name or empty for unassigned.
func checkStation(station string) error {
	if station == "" {
		return nil
	}
	if _, err := field.ParseStation(station); err != nil {
		return messages.Wrap(event.ErrInvalid, "teamsign.invalid_station")
	}
	return nil
}

func checkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxNameLength {
		return "", messages.Wrap(event.ErrInvalid, "teamsign.invalid_name", "max", maxNameLength)
	}
	return name, nil
}

// List returns every paired sign, by station then name.
func (s *Store) List(ctx context.Context) ([]Sign, error) {
	rows, err := s.Database.QueryContext(ctx,
		`SELECT id, name, station, device_id, token_hash, created_at FROM teamsigns
		ORDER BY station = '', station, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	signs := []Sign{}
	for rows.Next() {
		var sign Sign
		if err := rows.Scan(&sign.ID, &sign.Name, &sign.Station, &sign.DeviceID, &sign.tokenHash, &sign.CreatedAt); err != nil {
			return nil, err
		}
		signs = append(signs, sign)
	}
	return signs, rows.Err()
}

// Authenticate finds the sign a token belongs to.
func (s *Store) Authenticate(ctx context.Context, token string) (Sign, error) {
	signs, err := s.List(ctx)
	if err != nil {
		return Sign{}, err
	}
	hash := hashToken(token)
	for _, sign := range signs {
		if subtle.ConstantTimeCompare(hash, sign.tokenHash) == 1 {
			return sign, nil
		}
	}
	return Sign{}, ErrUnknown
}

// stationTaken reports another sign already assigned to the station.
func stationTaken(ctx context.Context, tx *sql.Tx, station, exceptID string) (string, error) {
	if station == "" {
		return "", nil
	}
	var name string
	err := tx.QueryRowContext(ctx, `SELECT name FROM teamsigns WHERE station = ? AND id <> ?`, station, exceptID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// Create pairs a new sign and returns it with the token it must use from now on.
func (s *Store) Create(ctx context.Context, name, station, deviceID string, now time.Time) (Sign, string, error) {
	name, err := checkName(name)
	if err != nil {
		return Sign{}, "", err
	}
	if err := checkStation(station); err != nil {
		return Sign{}, "", err
	}
	id, err := randomHex(idBytes)
	if err != nil {
		return Sign{}, "", err
	}
	token, err := randomHex(tokenBytes)
	if err != nil {
		return Sign{}, "", err
	}
	tx, err := s.Database.BeginTx(ctx, nil)
	if err != nil {
		return Sign{}, "", err
	}
	defer tx.Rollback()
	if taken, err := stationTaken(ctx, tx, station, id); err != nil {
		return Sign{}, "", err
	} else if taken != "" {
		return Sign{}, "", messages.Wrap(event.ErrConflict, "teamsign.station_taken", "station", station, "name", taken)
	}
	sign := Sign{ID: id, Name: name, Station: station, DeviceID: deviceID, CreatedAt: now.UnixMilli(), tokenHash: hashToken(token)}
	if _, err := tx.ExecContext(ctx, `INSERT INTO teamsigns (id, name, station, device_id, token_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, sign.ID, sign.Name, sign.Station, sign.DeviceID, sign.tokenHash, sign.CreatedAt); err != nil {
		return Sign{}, "", err
	}
	return sign, token, tx.Commit()
}

// Change renames a sign or moves it to another station; an empty station unassigns it.
func (s *Store) Change(ctx context.Context, id, name, station string) (Sign, error) {
	name, err := checkName(name)
	if err != nil {
		return Sign{}, err
	}
	if err := checkStation(station); err != nil {
		return Sign{}, err
	}
	tx, err := s.Database.BeginTx(ctx, nil)
	if err != nil {
		return Sign{}, err
	}
	defer tx.Rollback()
	if taken, err := stationTaken(ctx, tx, station, id); err != nil {
		return Sign{}, err
	} else if taken != "" {
		return Sign{}, messages.Wrap(event.ErrConflict, "teamsign.station_taken", "station", station, "name", taken)
	}
	result, err := tx.ExecContext(ctx, `UPDATE teamsigns SET name = ?, station = ? WHERE id = ?`, name, station, id)
	if err != nil {
		return Sign{}, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return Sign{}, ErrUnknown
	}
	if err := tx.Commit(); err != nil {
		return Sign{}, err
	}
	return s.get(ctx, id)
}

// SetDeviceID remembers the board a sign runs on, as its hello reports it.
func (s *Store) SetDeviceID(ctx context.Context, id, deviceID string) error {
	_, err := s.Database.ExecContext(ctx, `UPDATE teamsigns SET device_id = ? WHERE id = ?`, deviceID, id)
	return err
}

// Delete unpairs a sign; its token stops working at once.
func (s *Store) Delete(ctx context.Context, id string) error {
	result, err := s.Database.ExecContext(ctx, `DELETE FROM teamsigns WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return ErrUnknown
	}
	return nil
}

func (s *Store) get(ctx context.Context, id string) (Sign, error) {
	signs, err := s.List(ctx)
	if err != nil {
		return Sign{}, err
	}
	for _, sign := range signs {
		if sign.ID == id {
			return sign, nil
		}
	}
	return Sign{}, ErrUnknown
}
