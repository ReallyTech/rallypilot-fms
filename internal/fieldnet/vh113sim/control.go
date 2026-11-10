package vh113sim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

// SetOptions changes protocol behavior while preserving accepted configuration.
func (simulator *Simulator) SetOptions(options Options) {
	simulator.mu.Lock()
	defer simulator.mu.Unlock()
	simulator.options = options
}

// SetUnresponsive holds requests until cleared or their context ends.
func (simulator *Simulator) SetUnresponsive(value bool) {
	simulator.mu.Lock()
	defer simulator.mu.Unlock()
	simulator.unresponsive = value
	close(simulator.changed)
	simulator.changed = make(chan struct{})
}

// Close releases hung requests during shutdown.
func (simulator *Simulator) Close() { simulator.SetUnresponsive(false) }

// State returns a detached summary.
func (simulator *Simulator) State() any {
	simulator.mu.Lock()
	defer simulator.mu.Unlock()
	ssids := map[string]string{}
	for name, station := range simulator.configuration.StationConfigurations {
		ssids[name] = station.SSID
	}
	return map[string]any{"configurations": simulator.configurations, "requests": simulator.requests, "ssids": ssids, "options": map[string]any{"error": simulator.options.ForceError, "delayMs": simulator.options.Delay.Milliseconds(), "wrongSsid": simulator.options.WrongSSID, "unresponsive": simulator.unresponsive}}
}

// ControlHandler exposes rehearsal controls.
func (simulator *Simulator) ControlHandler() http.Handler {
	return simcontrol.Handler(simulator.State, func(body json.RawMessage) error {
		var fault struct {
			Error        *bool
			DelayMs      *int
			WrongSSID    *string
			Unresponsive *bool
		}
		if err := simcontrol.Parse(body, &fault); err != nil {
			return err
		}
		if fault.DelayMs != nil && *fault.DelayMs < 0 {
			return fmt.Errorf("delayMs must be nonnegative")
		}
		simulator.mu.Lock()
		defer simulator.mu.Unlock()
		if fault.Error != nil {
			simulator.options.ForceError = *fault.Error
		}
		if fault.DelayMs != nil {
			simulator.options.Delay = time.Duration(*fault.DelayMs) * time.Millisecond
		}
		if fault.WrongSSID != nil {
			simulator.options.WrongSSID = *fault.WrongSSID
		}
		if fault.Unresponsive != nil {
			simulator.unresponsive = *fault.Unresponsive
			close(simulator.changed)
			simulator.changed = make(chan struct{})
		}
		return nil
	}, func() {
		simulator.mu.Lock()
		defer simulator.mu.Unlock()
		simulator.options.ForceError = false
		simulator.options.Delay = 0
		simulator.options.WrongSSID = ""
		simulator.unresponsive = false
		close(simulator.changed)
		simulator.changed = make(chan struct{})
	})
}
