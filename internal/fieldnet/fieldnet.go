// Package fieldnet programs the field access point and team router.
package fieldnet

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// KeyLookup looks up a team wireless key.
type KeyLookup func(context.Context, int) (string, error)

// AccessPointConfig contains access point settings.
type AccessPointConfig struct {
	Enabled           bool
	Address, Password string
	Channel           int
}

// RouterConfig contains router settings.
type RouterConfig struct {
	Enabled                     bool
	Address, Username, Password string
	DeviceTemplate              string
	GatewayHost                 int
}

// Config contains field network settings.
type Config struct {
	AccessPoint AccessPointConfig
	Router      RouterConfig
	Timeout     time.Duration
}

// DeviceState describes a device state.
type DeviceState string

const (
	// StateDisabled indicates that the device is disabled.
	StateDisabled DeviceState = "disabled"
	// StateUnknown indicates that the device has not been checked.
	StateUnknown DeviceState = "unknown"
	// StateOK indicates that the last device operation succeeded.
	StateOK DeviceState = "ok"
	// StateConfiguring indicates that device configuration is in progress.
	StateConfiguring DeviceState = "configuring"
	// StateError indicates that the last device operation failed.
	StateError DeviceState = "error"
)

// DeviceStatus reports device state.
type DeviceStatus struct {
	Enabled   bool        `json:"enabled"`
	State     DeviceState `json:"state"`
	Error     string      `json:"error,omitempty"`
	CheckedAt time.Time   `json:"checkedAt"`
}

// WifiStatus reports station wireless telemetry.
type WifiStatus struct {
	Team          int     `json:"team"`
	Linked        bool    `json:"linked"`
	Quality       int     `json:"quality"`
	SignalNoiseDb int     `json:"signalNoiseDb"`
	RxMbps        float64 `json:"rxMbps"`
	TxMbps        float64 `json:"txMbps"`
	BandwidthMbps float64 `json:"bandwidthMbps"`
}

// Status reports field network status.
type Status struct {
	AccessPoint DeviceStatus                  `json:"accessPoint"`
	Router      DeviceStatus                  `json:"router"`
	Wifi        [field.NumStations]WifiStatus `json:"wifi"`
}

// Manager coordinates device configuration and monitoring.
type Manager struct {
	mu       sync.Mutex
	gate     chan struct{}
	config   Config
	keys     KeyLookup
	log      *slog.Logger
	status   Status
	desired  *APConfiguration
	revision uint64
}

// New creates an instance with the supplied settings.
func New(config Config, keys KeyLookup, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	manager := &Manager{
		keys: keys,
		log:  log,
		gate: make(chan struct{}, 1),
	}
	manager.Apply(config)
	return manager
}

// Apply replaces settings and resets status.
func (m *Manager) Apply(config Config) {
	config = withDefaults(config)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.config = config
	m.revision++
	m.desired = nil
	m.status = Status{
		AccessPoint: initialStatus(config.AccessPoint.Enabled),
		Router:      initialStatus(config.Router.Enabled),
	}
}
func initialStatus(enabled bool) DeviceStatus {
	state := StateDisabled
	if enabled {
		state = StateUnknown
	}
	return DeviceStatus{
		Enabled: enabled,
		State:   state,
	}
}

// Status returns a snapshot of current status.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// withDefaults fills the settings a form may leave empty.
func withDefaults(config Config) Config {
	if config.Timeout <= 0 {
		config.Timeout = 30 * time.Second
	}
	if config.Router.DeviceTemplate == "" {
		config.Router.DeviceTemplate = "br-lan.%d"
	}
	if config.Router.GatewayHost == 0 {
		config.Router.GatewayHost = 4
	}
	return config
}

func (m *Manager) snapshot() (Config, uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.config, m.revision
}
func (m *Manager) record(device string, revision uint64, state DeviceState, err error) {
	if err != nil {
		m.log.Warn("Field network operation failed", "device", device, "error", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if revision != m.revision {
		return
	}
	status := &m.status.AccessPoint
	if device == "router" {
		status = &m.status.Router
	}
	status.State = state
	status.CheckedAt = time.Now()
	status.Error = ""
	if err != nil {
		status.State = StateError
		status.Error = err.Error()
	}
}

// Configure configures enabled devices for the supplied teams.
func (m *Manager) Configure(ctx context.Context, teams [field.NumStations]int) error {
	config, revision := m.snapshot()
	if !config.AccessPoint.Enabled && !config.Router.Enabled {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, config.Timeout)
	defer cancel()
	select {
	case m.gate <- struct{}{}:
		defer func() {
			<-m.gate
		}()
	case <-bounded.Done():
		return bounded.Err()
	}
	results := make(chan error, 2)
	count := 0
	if config.AccessPoint.Enabled {
		count++
		go func() {
			m.record("access_point", revision, StateConfiguring, nil)
			err := m.configureAP(bounded, config.AccessPoint, teams, revision)
			m.record("access_point", revision, StateOK, err)
			results <- err
		}()
	}
	if config.Router.Enabled {
		count++
		go func() {
			m.record("router", revision, StateConfiguring, nil)
			err := m.configureRouter(bounded, config.Router, teams)
			m.record("router", revision, StateOK, err)
			results <- err
		}()
	}
	var first error
	for range count {
		err := <-results
		if first == nil {
			first = err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return first
}

// Test checks connectivity to the named device.
func (m *Manager) Test(ctx context.Context, device string) error {
	config, revision := m.snapshot()
	var err error
	switch device {
	case "access_point":
		_, err = readAP(ctx, config.AccessPoint)
	case "router":
		_, err = loginRouter(ctx, config.Router)
	default:
		return messages.Wrap(nil, "network.unknown_device", "device", device)
	}
	m.record(device, revision, StateOK, err)
	return err
}

// TestConfig makes one round trip to a device with settings not yet applied, such
// as those on a form before it is saved. The result does not touch the status.
func TestConfig(ctx context.Context, device string, config Config) error {
	config = withDefaults(config)
	var err error
	switch device {
	case "access_point":
		_, err = readAP(ctx, config.AccessPoint)
	case "router":
		_, err = loginRouter(ctx, config.Router)
	default:
		return messages.Wrap(nil, "network.unknown_device", "device", device)
	}
	return err
}

func pause(ctx context.Context, period time.Duration) error {
	timer := time.NewTimer(period)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Run monitors devices until the context is canceled.
func (m *Manager) Run(ctx context.Context) {
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		m.runAP(ctx)
	}()
	go func() {
		defer workers.Done()
		period := 5 * time.Second
		for ctx.Err() == nil {
			config, revision := m.snapshot()
			if config.Router.Enabled {
				select {
				case m.gate <- struct{}{}:
					session, err := loginRouter(ctx, config.Router)
					if err == nil {
						err = session.call(ctx, "network.interface", "dump", map[string]any{}, nil)
					}
					m.record("router", revision, StateOK, err)
					period = retryPeriod(period, 5*time.Second, err)
					<-m.gate
				default:
				}
			}
			if pause(ctx, period) != nil {
				return
			}
		}
	}()
	workers.Wait()
}

func retryPeriod(previous, minimum time.Duration, err error) time.Duration {
	if err == nil {
		return minimum
	}
	previous *= 2
	if previous > 30*time.Second {
		return 30 * time.Second
	}
	return previous
}
