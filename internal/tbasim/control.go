package tbasim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

// SetDown controls persistent service unavailability.
func (simulator *Simulator) SetDown(value bool) {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	simulator.down = value
}

// SetLatency delays responses without holding the state lock.
func (simulator *Simulator) SetLatency(value time.Duration) {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	simulator.latency = value
}

// State returns a detached summary of accepted content and faults.
func (simulator *Simulator) State() any {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	var matches []json.RawMessage
	_ = json.Unmarshal(simulator.bodies["matches/update"], &matches)
	return map[string]any{"calls": append([]string{}, simulator.calls...), "matchesSent": len(matches), "down": simulator.down, "latencyMs": simulator.latency.Milliseconds()}
}

// ControlHandler exposes the simulator's rehearsal controls.
func (simulator *Simulator) ControlHandler() http.Handler {
	return simcontrol.Handler(simulator.State, func(body json.RawMessage) error {
		var fault struct {
			Status    *int
			Code      *string
			Down      *bool
			LatencyMs *int
		}
		if err := simcontrol.Parse(body, &fault); err != nil {
			return err
		}
		if fault.LatencyMs != nil && *fault.LatencyMs < 0 {
			return fmt.Errorf("latencyMs must be nonnegative")
		}
		if fault.Status != nil && (*fault.Status < 400 || *fault.Status > 599) {
			return fmt.Errorf("status must be between 400 and 599")
		}
		simulator.mutex.Lock()
		defer simulator.mutex.Unlock()
		if fault.Down != nil {
			simulator.down = *fault.Down
		}
		if fault.LatencyMs != nil {
			simulator.latency = time.Duration(*fault.LatencyMs) * time.Millisecond
		}
		if fault.Status != nil {
			simulator.failureStatus = *fault.Status
		}

		return nil
	}, func() {
		simulator.mutex.Lock()
		defer simulator.mutex.Unlock()
		simulator.down = false
		simulator.latency = 0
		simulator.failureStatus = 0
	})
}
