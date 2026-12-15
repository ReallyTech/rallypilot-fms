package plc

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

const (
	inputBlockSize   = 19
	coreCoilCount    = 8
	resetPulseCycles = 5
	minimumBackoff   = 500 * time.Millisecond
	maximumBackoff   = 5 * time.Second
	stalenessPeriods = 3
)

// Status reports PLC connection and cycle health.
type Status struct {
	Enabled    bool      `json:"enabled"`
	Connected  bool      `json:"connected"`
	Healthy    bool      `json:"healthy"`
	Error      string    `json:"error,omitempty"`
	CycleMs    int       `json:"cycleMs"`
	LastGoodAt time.Time `json:"lastGoodAt"`
}

// Driver exchanges field data with the PLC.
type Driver struct {
	mutex       sync.Mutex
	config      Config
	logger      *slog.Logger
	client      *Client
	inputs      field.PLCInputs
	outputs     field.PLCOutputs
	status      Status
	wake        chan struct{}
	resetCycles int
}

// New creates a configured PLC driver.
func New(config Config, logger *slog.Logger) *Driver {
	if logger == nil {
		logger = slog.Default()
	}
	driver := &Driver{logger: logger, wake: make(chan struct{}, 1)}
	if err := driver.Apply(config); err != nil {
		driver.status.Error = err.Error()
	}
	return driver
}

// Apply validates and replaces the configuration.
func (driver *Driver) Apply(config Config) error {
	normalized, err := normalize(config)
	if err != nil {
		return err
	}
	driver.mutex.Lock()
	driver.config = normalized
	if driver.client != nil {
		driver.client.Close()
		driver.client = nil
	}
	driver.status = Status{Enabled: normalized.Enabled}
	driver.mutex.Unlock()
	select {
	case driver.wake <- struct{}{}:
	default:
	}
	return nil
}

// SetOutputs copies desired outputs and starts reset pulses on rising edges.
func (driver *Driver) SetOutputs(outputs field.PLCOutputs) {
	driver.mutex.Lock()
	defer driver.mutex.Unlock()
	if outputs.MatchReset && !driver.outputs.MatchReset {
		driver.resetCycles = resetPulseCycles
	}
	season := make(map[string]bool, len(outputs.Season))
	for name, value := range outputs.Season {
		season[name] = value
	}
	outputs.Season = season
	driver.outputs = outputs
}

// Status reports PLC connection and cycle health.
func (driver *Driver) Status() Status {
	driver.mutex.Lock()
	defer driver.mutex.Unlock()
	status := driver.status
	status.Healthy = driver.healthy()
	return status
}

// Inputs returns a snapshot of field inputs with current health.
func (driver *Driver) Inputs() field.PLCInputs {
	driver.mutex.Lock()
	defer driver.mutex.Unlock()
	inputs := driver.inputs
	inputs.Healthy = driver.healthy()
	for index := range inputs.Stations {
		inputs.Stations[index].Healthy = inputs.Healthy && inputs.Stations[index].Healthy
	}
	inputs.Counters = make(map[string]int, len(driver.inputs.Counters))
	for name, value := range driver.inputs.Counters {
		inputs.Counters[name] = value
	}
	return inputs
}

// Test checks connectivity by reading core inputs.
func (driver *Driver) Test(ctx context.Context) error {
	driver.mutex.Lock()
	config := driver.config
	driver.mutex.Unlock()
	return testConfig(ctx, config)
}

// TestConfig makes one round trip to a PLC with settings not yet applied, such as
// those on a form before it is saved.
func TestConfig(ctx context.Context, config Config) error {
	normalized, err := normalize(config)
	if err != nil {
		return err
	}
	return testConfig(ctx, normalized)
}

func testConfig(ctx context.Context, config Config) error {
	connection, err := (&net.Dialer{Timeout: config.Timeout}).DialContext(ctx, "tcp", config.Address)
	if err != nil {
		return messages.WrapCause(nil, err, "plc.connect_failed")
	}
	client := NewClient(connection, byte(config.UnitID), config.Timeout)
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	_, err = client.ReadDiscreteInputs(0, inputBlockSize)
	if err != nil {
		return messages.WrapCause(nil, err, "plc.read_failed")
	}
	return nil
}

func (driver *Driver) cycle(client *Client, config Config, heartbeat bool) (field.PLCInputs, error) {
	inputs := field.PLCInputs{Counters: map[string]int{}}
	bits, err := client.ReadDiscreteInputs(0, inputBlockSize)
	if err != nil {
		return inputs, err
	}
	inputs.FieldEStop = bits[0]
	for index := range inputs.Stations {
		inputs.Stations[index] = field.StopButtons{
			Healthy:      bits[13+index],
			EStopPressed: bits[1+2*index],
			AStopPressed: bits[2+2*index],
		}
	}
	if len(config.SeasonRegisters) > 0 {
		first, last := 1999, 0
		for _, point := range config.SeasonRegisters {
			if point.Address < first {
				first = point.Address
			}
			if point.Address > last {
				last = point.Address
			}
		}
		registers, err := client.ReadHoldingRegisters(first, last-first+1)
		if err != nil {
			return inputs, err
		}
		for _, point := range config.SeasonRegisters {
			inputs.Counters[point.Name] = int(registers[point.Address-first])
		}
	}
	driver.mutex.Lock()
	outputs := driver.outputs
	pulse := driver.resetCycles > 0
	driver.mutex.Unlock()
	coils := []bool{
		heartbeat,               // Coil address 0.
		pulse,                   // Coil address 1.
		outputs.Stack.Red,       // Coil address 2.
		outputs.Stack.Blue,      // Coil address 3.
		outputs.Stack.Orange,    // Coil address 4.
		outputs.Stack.Green,     // Coil address 5.
		outputs.Stack.Buzzer,    // Coil address 6.
		outputs.FieldResetLight, // Coil address 7.
	}
	for _, point := range config.SeasonCoils {
		for len(coils) <= point.Address {
			coils = append(coils, false)
		}
		coils[point.Address] = outputs.Season[point.Name]
	}
	if err := client.WriteMultipleCoils(0, coils); err != nil {
		return inputs, err
	}
	driver.mutex.Lock()
	if pulse && driver.resetCycles > 0 {
		driver.resetCycles--
	}
	driver.mutex.Unlock()
	inputs.Healthy = true
	return inputs, nil
}

// Run exchanges field data until the context is canceled.
func (driver *Driver) Run(ctx context.Context) {
	backoff := minimumBackoff
	heartbeat := false
	defer func() {
		driver.mutex.Lock()
		client := driver.client
		config := driver.config
		driver.mutex.Unlock()
		if client != nil {
			count := coreCoilCount
			for _, point := range config.SeasonCoils {
				if point.Address >= count {
					count = point.Address + 1
				}
			}
			client.connection.SetDeadline(time.Now())
			client.timeout = 50 * time.Millisecond
			_ = client.WriteMultipleCoils(0, make([]bool, count))
			client.Close()
		}
		driver.mutex.Lock()
		driver.client = nil
		driver.status.Connected = false
		driver.status.Healthy = false
		driver.mutex.Unlock()
	}()
	for ctx.Err() == nil {
		driver.mutex.Lock()
		config := driver.config
		client := driver.client
		driver.mutex.Unlock()
		delay := config.Period
		if !config.Enabled {
			delay = time.Hour
		} else {
			delay = driver.runCycle(ctx, config, client, &heartbeat, &backoff)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-driver.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// plcError words a failed exchange by its likely cause, so the crew knows whether
// to check the cable and power or the PLC program.
func plcError(err error, dialFailed bool, address string) string {
	var network net.Error
	switch {
	case dialFailed:
		return messages.New("plc.unreachable", "address", address, "error", messages.Describe(err)).String()
	case errors.As(err, &network) && network.Timeout():
		return messages.New("plc.no_response", "address", address).String()
	default:
		return messages.New("plc.communication_failed", "error", messages.Describe(err)).String()
	}
}

// healthy computes freshness while the caller holds driver.mutex.
func (driver *Driver) healthy() bool {
	status := driver.status
	return status.Enabled && status.Connected && status.Healthy &&
		time.Since(status.LastGoodAt) <= stalenessPeriods*driver.config.Period
}

// runCycle preserves retry and heartbeat state across connection attempts and exchanges.
func (driver *Driver) runCycle(ctx context.Context, config Config, client *Client,
	heartbeat *bool, backoff *time.Duration) (delay time.Duration) {
	started := time.Now()
	var err error
	// dialFailed tells a PLC that cannot be reached from one that answers too slowly.
	dialFailed := false
	if client == nil {
		var connection net.Conn
		connection, err = (&net.Dialer{Timeout: config.Timeout}).DialContext(ctx, "tcp", config.Address)
		dialFailed = err != nil
		if err == nil {
			client = NewClient(connection, byte(config.UnitID), config.Timeout)
			driver.mutex.Lock()
			if driver.config.Address == config.Address && driver.config.Enabled {
				driver.client = client
			} else {
				client.Close()
				err = messages.Wrap(nil, "plc.settings_changed")
			}
			driver.mutex.Unlock()
		}
	}
	var inputs field.PLCInputs
	if err == nil {
		stop := context.AfterFunc(ctx, func() { client.Close() })
		*heartbeat = !*heartbeat
		inputs, err = driver.cycle(client, config, *heartbeat)
		stop()
	}
	driver.mutex.Lock()
	if driver.client == client {
		previous := driver.status.Healthy
		previousError := driver.status.Error
		driver.status.Connected = err == nil
		driver.status.Healthy = err == nil
		if err != nil {
			driver.status.Error = plcError(err, dialFailed, config.Address)
			if client != nil {
				client.Close()
			}
			driver.client = nil
		} else {
			driver.inputs = inputs
			driver.status.Error = ""
			driver.status.LastGoodAt = time.Now()
			driver.status.CycleMs = int(time.Since(started).Milliseconds())
			driver.status.Healthy = time.Since(started) <= stalenessPeriods*config.Period
		}
		if previous != driver.status.Healthy || (previousError == "") != (driver.status.Error == "") {
			driver.logger.Info("PLC health changed", "healthy", driver.status.Healthy, "error", driver.status.Error)
		}
	}
	driver.mutex.Unlock()
	if err != nil {
		delay = *backoff
		*backoff *= 2
		if *backoff > maximumBackoff {
			*backoff = maximumBackoff
		}
	} else {
		*backoff = minimumBackoff
		delay = config.Period - time.Since(started)
		if delay < 0 {
			delay = 0
		}
	}
	return delay
}
