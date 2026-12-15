// Package fielddevices applies the event's field hardware settings to the drivers
// that run the access point, the router, the PLC and the Driver Station service,
// and reports on them in one place.
package fielddevices

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/fieldnet"
	"github.com/penguin04172/rallypilot-fms/internal/plc"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/games"
)

// LiteSwitch is the part of the Driver Station service that follows lite mode.
type LiteSwitch interface {
	SetLite(on bool)
}

// FieldSetter is the part of the arena that follows the field hardware.
type FieldSetter interface {
	SetFieldSetup(ctx context.Context, setup arena.FieldSetup) error
}

// Status is every field device at once. It holds no secrets.
type Status struct {
	Network fieldnet.Status `json:"network"`
	PLC     plc.Status      `json:"plc"`
}

// Service owns the field network and PLC drivers.
type Service struct {
	events  *event.Store
	network *fieldnet.Manager
	plc     *plc.Driver
	lite    LiteSwitch
	log     *slog.Logger
	// manageNetwork mirrors the setting; a match load reads it from the network goroutine.
	manageNetwork atomic.Bool
	arena         FieldSetter
}

// New returns a Service whose drivers start with nothing enabled. Call Load to apply
// the stored settings once the arena exists.
func New(events *event.Store, lite LiteSwitch, log *slog.Logger) *Service {
	return &Service{
		events:  events,
		network: fieldnet.New(fieldnet.Config{}, events.WPAKey, log),
		plc:     plc.New(plc.Config{}, log),
		lite:    lite,
		log:     log,
	}
}

// Network is what a match load calls to program the field network.
func (s *Service) Network() arena.Network {
	return managedNetwork{service: s}
}

// PLC is the field PLC for the arena.
func (s *Service) PLC() arena.FieldIO {
	return s.plc
}

// Load applies the stored settings and remembers the arena for later changes.
func (s *Service) Load(ctx context.Context, fieldArena FieldSetter) error {
	s.arena = fieldArena
	devices, err := s.events.FieldDevices(ctx)
	if err != nil {
		return err
	}
	return s.Apply(ctx, devices)
}

// Apply hands new settings to every driver.
func (s *Service) Apply(ctx context.Context, devices event.FieldDevices) error {
	s.manageNetwork.Store(devices.ManageNetwork)
	s.network.Apply(networkConfig(devices))
	config, err := s.plcConfig(ctx, devices)
	if err != nil {
		return err
	}
	if err := s.plc.Apply(config); err != nil {
		return fmt.Errorf("PLC settings: %w", err)
	}
	s.lite.SetLite(devices.DriverStationLite)
	if s.arena == nil {
		return nil
	}
	return s.arena.SetFieldSetup(ctx, arena.FieldSetup{
		PLCEnabled:    devices.PLC.Enabled,
		ButtonSources: devices.ButtonSources,
	})
}

func networkConfig(devices event.FieldDevices) fieldnet.Config {
	return fieldnet.Config{
		AccessPoint: fieldnet.AccessPointConfig{
			Enabled:  devices.AccessPoint.Enabled,
			Address:  devices.AccessPoint.Address,
			Password: devices.AccessPoint.Password,
			Channel:  devices.AccessPoint.Channel,
		},
		Router: fieldnet.RouterConfig{
			Enabled:        devices.Router.Enabled,
			Address:        devices.Router.Address,
			Username:       devices.Router.Username,
			Password:       devices.Router.Password,
			DeviceTemplate: devices.Router.DeviceTemplate,
			GatewayHost:    devices.Router.GatewayHost,
		},
		Timeout: time.Duration(devices.NetworkTimeoutSeconds) * time.Second,
	}
}

// plcConfig reads the season's PLC points; a season change takes effect when
// device settings are next applied, including at startup.
func (s *Service) plcConfig(ctx context.Context, devices event.FieldDevices) (plc.Config, error) {
	settings, err := s.events.Settings(ctx)
	if err != nil {
		return plc.Config{}, err
	}
	var points season.PLCPoints
	if game, ok := games.Lookup(settings.SeasonID); ok {
		points = game.Info().PLCPoints
	}
	return plc.Config{
		Enabled:         devices.PLC.Enabled,
		Address:         devices.PLC.Address,
		UnitID:          devices.PLC.UnitID,
		SeasonCoils:     namedPoints(points.Outputs, devices.PLC.Points),
		SeasonRegisters: namedPoints(points.Counters, devices.PLC.Points),
	}, nil
}

// Run keeps the drivers polling until ctx ends.
func (s *Service) Run(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.plc.Run(ctx)
	}()
	s.network.Run(ctx)
	<-done
}

// Status reports every device without waiting on any of them.
func (s *Service) Status() any {
	return Status{Network: s.network.Status(), PLC: s.plc.Status()}
}

// Test makes one round trip to a device. With settings given, such as an unsaved
// form, it uses those instead of the applied ones and leaves the status alone.
func (s *Service) Test(ctx context.Context, device string, devices *event.FieldDevices) error {
	if devices == nil {
		if device == "plc" {
			return s.plc.Test(ctx)
		}
		return s.network.Test(ctx, device)
	}
	if device == "plc" {
		config, err := s.plcConfig(ctx, *devices)
		if err != nil {
			return err
		}
		return plc.TestConfig(ctx, config)
	}
	return fieldnet.TestConfig(ctx, device, networkConfig(*devices))
}

// managedNetwork skips the field network when the event leaves it alone.
type managedNetwork struct {
	service *Service
}

func (n managedNetwork) Configure(ctx context.Context, teams [field.NumStations]int) error {
	if !n.service.manageNetwork.Load() {
		return nil
	}
	return n.service.network.Configure(ctx, teams)
}

func namedPoints(points []season.PLCPoint, addresses map[string]int) []plc.NamedPoint {
	named := make([]plc.NamedPoint, 0, len(points))
	for _, point := range points {
		address := point.DefaultAddress
		if configured, ok := addresses[point.Name]; ok {
			address = configured
		}
		named = append(named, plc.NamedPoint{Name: point.Name, Address: address})
	}
	return named
}
