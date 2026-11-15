package event

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func openDevicesStore(t *testing.T) *Store {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewStore(db)
}

func TestFieldDevicesDefaultAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	events := openDevicesStore(t)
	devices, err := events.FieldDevices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(devices, DefaultFieldDevices()) {
		t.Fatalf("new event should have default devices: %+v", devices)
	}

	devices.PLC = PLCSettings{Enabled: true, Address: " 10.0.100.10 ", UnitID: 1, Points: map[string]int{"red_hub_motor": 30}}
	devices.ButtonSources[field.R2] = field.ButtonsPLC
	devices.ButtonSources[field.B1] = field.ButtonsNode
	devices.Router = RouterSettings{Enabled: true, Address: "10.0.100.1", Username: "fms", Password: "secret",
		DeviceTemplate: "eth1.%d", GatewayHost: 4}
	if err := events.SaveFieldDevices(ctx, devices); err != nil {
		t.Fatal(err)
	}
	stored, err := events.FieldDevices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored.PLC.Address != "10.0.100.10" || stored.Router.Password != "secret" ||
		stored.ButtonSources[field.B1] != field.ButtonsNode || stored.PLC.Points["red_hub_motor"] != 30 {
		t.Errorf("stored devices differ: %+v", stored)
	}
}

// Settings saved while the timeout was named after Prestart keep their value.
func TestFieldDevicesReadPrestartTimeout(t *testing.T) {
	ctx := context.Background()
	events := openDevicesStore(t)
	if _, err := events.db.ExecContext(ctx,
		`UPDATE field_devices SET settings = '{"manageNetwork":true,"prestartTimeoutSeconds":90}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	devices, err := events.FieldDevices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if devices.NetworkTimeoutSeconds != 90 {
		t.Errorf("timeout = %d, want 90", devices.NetworkTimeoutSeconds)
	}
}

func TestFieldDevicesRefused(t *testing.T) {
	cases := map[string]func(*FieldDevices){
		"plc buttons without plc":   func(d *FieldDevices) { d.ButtonSources[field.R1] = field.ButtonsPLC },
		"unknown source":            func(d *FieldDevices) { d.ButtonSources[field.R1] = "wire" },
		"router without address":    func(d *FieldDevices) { d.Router.Enabled = true; d.Router.Username = "fms" },
		"template without number":   func(d *FieldDevices) { d.Router.DeviceTemplate = "eth1" },
		"template with two verbs":   func(d *FieldDevices) { d.Router.DeviceTemplate = "eth%d.%d" },
		"timeout too short":         func(d *FieldDevices) { d.NetworkTimeoutSeconds = 1 },
		"access point no address":   func(d *FieldDevices) { d.AccessPoint.Enabled = true },
		"unit id out of range":      func(d *FieldDevices) { d.PLC.UnitID = 300 },
		"gateway host out of range": func(d *FieldDevices) { d.Router.GatewayHost = 0 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			devices := DefaultFieldDevices()
			change(&devices)
			if err := devices.Check(); !errors.Is(err, ErrInvalid) {
				t.Errorf("want ErrInvalid, got %v", err)
			}
		})
	}
}

func TestTeamsGetWPAKeys(t *testing.T) {
	ctx := context.Background()
	events := openDevicesStore(t)
	if err := events.SaveTeams(ctx, []Team{{Number: 254}, {Number: 1678}}); err != nil {
		t.Fatal(err)
	}
	keys, err := events.WPAKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || len(keys[0].WPAKey) != wpaKeyLength || keys[0].WPAKey == keys[1].WPAKey {
		t.Fatalf("each team needs its own generated key: %+v", keys)
	}

	// Saving the team again keeps its key.
	if err := events.SaveTeams(ctx, []Team{{Number: 254, Name: "Cheesy"}}); err != nil {
		t.Fatal(err)
	}
	again, err := events.WPAKey(ctx, 254)
	if err != nil || again != keys[0].WPAKey {
		t.Errorf("key changed on update: %q, %v", again, err)
	}

	if _, err := events.SetWPAKey(ctx, 254, "short"); !errors.Is(err, ErrInvalid) {
		t.Errorf("short key: %v", err)
	}
	if _, err := events.SetWPAKey(ctx, 9999, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing team: %v", err)
	}
	set, err := events.SetWPAKey(ctx, 254, "radio-key-254")
	if err != nil || set != "radio-key-254" {
		t.Errorf("set key: %q, %v", set, err)
	}
	for _, key := range []string{NewWPAKey(), NewWPAKey()} {
		if strings.ContainsAny(key, "0O1lIo") {
			t.Errorf("key %q holds a character that is easy to misread", key)
		}
	}
}

func TestPLCPointValidation(t *testing.T) {
	for _, points := range []map[string]int{
		{"red_hub_motor": 7}, {"red_hub_count": 2000}, {"unknown": -1},
		{"red_hub_motor": 17}, {"red_hub_count": 1},
	} {
		devices := DefaultFieldDevices()
		devices.PLC.Points = points
		if err := devices.Check(); err == nil {
			t.Fatalf("accepted %v", points)
		}
	}
}

func TestRegenerateWPAKeysUsesTheShortFormat(t *testing.T) {
	ctx := context.Background()
	events := openDevicesStore(t)
	if err := events.SaveTeams(ctx, []Team{{Number: 254}, {Number: 1678}}); err != nil {
		t.Fatal(err)
	}
	if _, err := events.SetWPAKey(ctx, 254, "an-old-sixteen-k"); err != nil {
		t.Fatal(err)
	}
	if err := events.RegenerateWPAKeys(ctx); err != nil {
		t.Fatal(err)
	}
	keys, err := events.WPAKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if len(key.WPAKey) != wpaKeyLength || strings.Trim(key.WPAKey, wpaKeyAlphabet) != "" {
			t.Errorf("team %d key %q is not %d characters from the short alphabet", key.Number, key.WPAKey, wpaKeyLength)
		}
	}
}
