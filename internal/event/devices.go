package event

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/games"
)

const (
	defaultNetworkTimeoutSeconds = 30
	maxNetworkTimeoutSeconds     = 300
	defaultGatewayHost           = 4
	defaultRouterDeviceTemplate  = "br-lan.%d"
	defaultPLCUnitID             = 1

	// A key is copied by hand onto a robot radio, so it is short, upper case only and
	// leaves out characters that are easy to misread (0/O, 1/I, B/8, S/5). Ten of
	// these 28 characters still give about 48 bits.
	wpaKeyLength    = 10
	wpaKeyAlphabet  = "ACDEFGHJKLMNPQRTUVWXYZ234679"
	minWPAKeyLength = 8
	maxWPAKeyLength = 63
)

// AccessPointSettings is the field access point.
type AccessPointSettings struct {
	Enabled  bool   `json:"enabled"`
	Address  string `json:"address"`
	Password string `json:"password"`
	Channel  int    `json:"channel"`
}

// RouterSettings is the OpenWrt router that serves the team subnets.
type RouterSettings struct {
	Enabled  bool   `json:"enabled"`
	Address  string `json:"address"`
	Username string `json:"username"`
	Password string `json:"password"`
	// DeviceTemplate names each team VLAN's device from its number, such as "eth1.%d".
	DeviceTemplate string `json:"deviceTemplate"`
	// GatewayHost is the last octet of every team subnet's gateway address.
	GatewayHost int `json:"gatewayHost"`
}

// PLCSettings is the field PLC.
type PLCSettings struct {
	Points  map[string]int `json:"points,omitempty"`
	Enabled bool           `json:"enabled"`
	Address string         `json:"address"`
	UnitID  int            `json:"unitId"`
}

// FieldDevices is the field hardware. Passwords are stored in plain text because
// FMS must log in with them; the API only ever writes them.
type FieldDevices struct {
	// ManageNetwork lets a match load program the access point and router. It is apart
	// from using Driver Stations, so practice can run on a flat network.
	ManageNetwork bool `json:"manageNetwork"`
	// DriverStationLite asks Driver Stations to keep their own stop key, for
	// stations without physical buttons.
	DriverStationLite bool `json:"driverStationLite"`
	// NetworkTimeoutSeconds bounds one attempt at programming the network.
	NetworkTimeoutSeconds int                                   `json:"networkTimeoutSeconds"`
	AccessPoint           AccessPointSettings                   `json:"accessPoint"`
	Router                RouterSettings                        `json:"router"`
	PLC                   PLCSettings                           `json:"plc"`
	ButtonSources         [field.NumStations]field.ButtonSource `json:"buttonSources"`
}

// DefaultFieldDevices is a field with nothing attached.
func DefaultFieldDevices() FieldDevices {
	devices := FieldDevices{
		ManageNetwork:         true,
		NetworkTimeoutSeconds: defaultNetworkTimeoutSeconds,
		Router:                RouterSettings{DeviceTemplate: defaultRouterDeviceTemplate, GatewayHost: defaultGatewayHost},
		PLC:                   PLCSettings{UnitID: defaultPLCUnitID},
	}
	for i := range devices.ButtonSources {
		devices.ButtonSources[i] = field.ButtonsNone
	}
	return devices
}

// Check refuses settings no device could use.
func (d FieldDevices) Check() error {
	if d.NetworkTimeoutSeconds < 5 || d.NetworkTimeoutSeconds > maxNetworkTimeoutSeconds {
		return messages.Wrap(ErrInvalid, "devices.network_timeout", "max", maxNetworkTimeoutSeconds)
	}
	if d.AccessPoint.Enabled && strings.TrimSpace(d.AccessPoint.Address) == "" {
		return messages.Wrap(ErrInvalid, "devices.ap_address_required")
	}
	if d.AccessPoint.Channel < 0 || d.AccessPoint.Channel > 233 {
		return messages.Wrap(ErrInvalid, "devices.ap_channel")
	}
	if d.Router.Enabled && (strings.TrimSpace(d.Router.Address) == "" || strings.TrimSpace(d.Router.Username) == "") {
		return messages.Wrap(ErrInvalid, "devices.router_required")
	}
	if strings.Count(d.Router.DeviceTemplate, "%d") != 1 || strings.Count(d.Router.DeviceTemplate, "%") != 1 {
		return messages.Wrap(ErrInvalid, "devices.vlan_name")
	}
	if d.Router.GatewayHost < 1 || d.Router.GatewayHost > 254 {
		return messages.Wrap(ErrInvalid, "devices.gateway_host")
	}
	if d.PLC.Enabled && strings.TrimSpace(d.PLC.Address) == "" {
		return messages.Wrap(ErrInvalid, "devices.plc_address_required")
	}
	if d.PLC.UnitID < 0 || d.PLC.UnitID > 247 {
		return messages.Wrap(ErrInvalid, "devices.plc_unit_id")
	}
	for _, game := range games.All() {
		points := game.Info().PLCPoints
		for area, declarations := range [][]season.PLCPoint{points.Counters, points.Outputs} {
			used := map[int]string{}
			for _, point := range declarations {
				address := point.DefaultAddress
				if configured, ok := d.PLC.Points[point.Name]; ok {
					address = configured
				}
				if address < 0 || area == 0 && address > 1999 || area == 1 && address < 8 {
					return messages.Wrap(ErrInvalid, "devices.plc_point_address", "point", point.Name)
				}
				if previous, ok := used[address]; ok {
					return messages.Wrap(ErrInvalid, "devices.plc_point_duplicate", "point", point.Name, "other", previous)
				}
				used[address] = point.Name
			}
		}
	}
	for name, address := range d.PLC.Points {
		if address < 0 {
			return messages.Wrap(ErrInvalid, "devices.plc_point_negative", "point", name)
		}
	}
	for i, source := range d.ButtonSources {
		if !source.Valid() {
			return messages.Wrap(ErrInvalid, "devices.button_source", "station", field.Station(i))
		}
		if source == field.ButtonsPLC && !d.PLC.Enabled {
			return messages.Wrap(ErrInvalid, "devices.button_needs_plc", "station", field.Station(i))
		}
	}
	return nil
}

// FieldDevices returns the stored field hardware settings.
func (s *Store) FieldDevices(ctx context.Context) (FieldDevices, error) {
	var text string
	if err := s.db.QueryRowContext(ctx, `SELECT settings FROM field_devices WHERE id = 1`).Scan(&text); err != nil {
		return FieldDevices{}, err
	}
	// Fields missing from older documents keep their defaults.
	devices := DefaultFieldDevices()
	if err := json.Unmarshal([]byte(text), &devices); err != nil {
		return FieldDevices{}, fmt.Errorf("field devices: %w", err)
	}
	// Documents saved before Prestart was removed name the timeout after it.
	var legacy struct {
		NetworkTimeoutSeconds  *int `json:"networkTimeoutSeconds"`
		PrestartTimeoutSeconds int  `json:"prestartTimeoutSeconds"`
	}
	if err := json.Unmarshal([]byte(text), &legacy); err == nil &&
		legacy.NetworkTimeoutSeconds == nil && legacy.PrestartTimeoutSeconds != 0 {
		devices.NetworkTimeoutSeconds = legacy.PrestartTimeoutSeconds
	}
	return devices, nil
}

// SaveFieldDevices replaces the field hardware settings.
func (s *Store) SaveFieldDevices(ctx context.Context, devices FieldDevices) error {
	devices, err := CheckedFieldDevices(devices)
	if err != nil {
		return err
	}
	text, err := json.Marshal(devices)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE field_devices SET settings = ? WHERE id = 1`, string(text))
	return err
}

// CheckedFieldDevices trims the settings as typed and refuses any that cannot work,
// as saving does.
func CheckedFieldDevices(devices FieldDevices) (FieldDevices, error) {
	devices.AccessPoint.Address = strings.TrimSpace(devices.AccessPoint.Address)
	devices.Router.Address = strings.TrimSpace(devices.Router.Address)
	devices.Router.Username = strings.TrimSpace(devices.Router.Username)
	devices.PLC.Address = strings.TrimSpace(devices.PLC.Address)
	if err := devices.Check(); err != nil {
		return FieldDevices{}, err
	}
	return devices, nil
}

// NewWPAKey returns a random key for a team's robot radio.
func NewWPAKey() string {
	return randomFrom(wpaKeyAlphabet, wpaKeyLength)
}

func randomFrom(alphabet string, length int) string {
	key := make([]byte, length)
	// rand.Read never fails on supported platforms; a short read would panic in
	// crypto/rand itself rather than return a weak key.
	random := make([]byte, length)
	_, _ = rand.Read(random)
	for i, value := range random {
		// 256 is not a multiple of the alphabet length, so reject values that would
		// favour the first characters.
		for int(value) >= 256-256%len(alphabet) {
			var retry [1]byte
			_, _ = rand.Read(retry[:])
			value = retry[0]
		}
		key[i] = alphabet[int(value)%len(alphabet)]
	}
	return string(key)
}

// CheckWPAKey refuses a key the access point would not accept.
func CheckWPAKey(key string) error {
	if len(key) < minWPAKeyLength || len(key) > maxWPAKeyLength {
		return messages.Wrap(ErrInvalid, "devices.wpa_length", "min", minWPAKeyLength, "max", maxWPAKeyLength)
	}
	for _, character := range key {
		if character < 0x20 || character > 0x7e {
			return messages.Wrap(ErrInvalid, "devices.wpa_ascii")
		}
	}
	return nil
}

// TeamWPAKey is one team's key, for field staff only.
type TeamWPAKey struct {
	Number int    `json:"number"`
	WPAKey string `json:"wpaKey"`
}

// WPAKeys lists every team's key.
func (s *Store) WPAKeys(ctx context.Context) ([]TeamWPAKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT number, wpa_key FROM teams ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []TeamWPAKey{}
	for rows.Next() {
		var key TeamWPAKey
		if err := rows.Scan(&key.Number, &key.WPAKey); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// WPAKey returns one team's key, which the access point driver needs at each match load.
func (s *Store) WPAKey(ctx context.Context, team int) (string, error) {
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT wpa_key FROM teams WHERE number = ?`, team).Scan(&key)
	if err != nil {
		return "", fmt.Errorf("team %d WPA key: %w", team, err)
	}
	if key == "" {
		return "", messages.Wrap(ErrConflict, "devices.no_wpa_key", "team", team)
	}
	return key, nil
}

// SetWPAKey sets one team's key, or makes a new one when key is empty.
func (s *Store) SetWPAKey(ctx context.Context, team int, key string) (string, error) {
	if key == "" {
		key = NewWPAKey()
	}
	if err := CheckWPAKey(key); err != nil {
		return "", err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE teams SET wpa_key = ? WHERE number = ?`, key, team)
	if err != nil {
		return "", err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return "", err
	} else if changed == 0 {
		return "", ErrNotFound
	}
	return key, nil
}

// RegenerateWPAKeys gives every team a new key, for an event switching to the
// short key format before radios are programmed.
func (s *Store) RegenerateWPAKeys(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE teams SET wpa_key = ''`); err != nil {
		return err
	}
	if err := fillMissingWPAKeys(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// fillMissingWPAKeys gives every team without a key a new one.
func fillMissingWPAKeys(ctx context.Context, q Querier) error {
	rows, err := q.QueryContext(ctx, `SELECT number FROM teams WHERE wpa_key = ''`)
	if err != nil {
		return err
	}
	var missing []int
	for rows.Next() {
		var number int
		if err := rows.Scan(&number); err != nil {
			rows.Close()
			return err
		}
		missing = append(missing, number)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, number := range missing {
		if _, err := q.ExecContext(ctx, `UPDATE teams SET wpa_key = ? WHERE number = ?`, NewWPAKey(), number); err != nil {
			return err
		}
	}
	return nil
}
