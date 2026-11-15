package fielddevices

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/fieldnet/vh113sim"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

type recordedLite struct{ on bool }

func (r *recordedLite) SetLite(on bool) { r.on = on }

type recordedSetup struct{ setups []arena.FieldSetup }

func (r *recordedSetup) SetFieldSetup(_ context.Context, setup arena.FieldSetup) error {
	r.setups = append(r.setups, setup)
	return nil
}

func TestApplyReachesEveryPart(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	events := event.NewStore(db)
	if err := events.SaveTeams(ctx, []event.Team{{Number: 254}}); err != nil {
		t.Fatal(err)
	}

	accessPoint := vh113sim.New(vh113sim.Options{})
	server := httptest.NewServer(accessPoint)
	t.Cleanup(server.Close)

	lite := &recordedLite{}
	setter := &recordedSetup{}
	service := New(events, lite, slog.New(slog.DiscardHandler))
	devices := event.DefaultFieldDevices()
	devices.DriverStationLite = true
	devices.ManageNetwork = false
	devices.AccessPoint = event.AccessPointSettings{Enabled: true, Address: server.URL, Channel: 5}
	devices.ButtonSources[field.B2] = field.ButtonsNode
	if err := events.SaveFieldDevices(ctx, devices); err != nil {
		t.Fatal(err)
	}
	if err := service.Load(ctx, setter); err != nil {
		t.Fatal(err)
	}
	if !lite.on {
		t.Error("lite mode should reach the Driver Station service")
	}
	if len(setter.setups) != 1 || setter.setups[0].ButtonSources[field.B2] != field.ButtonsNode {
		t.Fatalf("arena setup: %+v", setter.setups)
	}

	// With the network unmanaged, a match load leaves the access point alone.
	teams := [field.NumStations]int{254}
	if err := service.Network().Configure(ctx, teams); err != nil {
		t.Fatal(err)
	}
	if configurations(accessPoint) != 0 {
		t.Error("an unmanaged network must not be configured")
	}

	devices.ManageNetwork = true
	if err := service.Apply(ctx, devices); err != nil {
		t.Fatal(err)
	}
	if err := service.Network().Configure(ctx, teams); err != nil {
		t.Fatal(err)
	}
	if configurations(accessPoint) != 1 {
		t.Errorf("a managed network should be configured once, got %d", configurations(accessPoint))
	}
}

func configurations(simulator *vh113sim.Simulator) int {
	_, configured := simulator.Counts()
	return configured
}
