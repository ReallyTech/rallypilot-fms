// Package vh113sim provides an in-process VH-113 protocol simulator.
package vh113sim

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/fieldnet"
)

// Options controls simulator behavior.
type Options struct {
	Delay      time.Duration
	ForceError bool
	WrongSSID  string
	Password   string
	Log        *slog.Logger
}

// Simulator serves the VH-113 HTTP protocol.
type Simulator struct {
	unresponsive             bool
	changed                  chan struct{}
	mu                       sync.Mutex
	options                  Options
	configuration            fieldnet.APConfiguration
	accepted                 time.Time
	requests, configurations int
}

// New creates an instance with the supplied settings.
func New(options Options) *Simulator {
	return &Simulator{
		options: options, changed: make(chan struct{}),
	}
}

// Counts returns request and configuration counts.
func (simulator *Simulator) Counts() (requests, configurations int) {
	simulator.mu.Lock()
	defer simulator.mu.Unlock()
	return simulator.requests, simulator.configurations
}

// Reboot replaces the current setup to model a device restoring an old setup.
func (simulator *Simulator) Reboot(configuration fieldnet.APConfiguration) {
	simulator.mu.Lock()
	defer simulator.mu.Unlock()
	simulator.configuration = configuration
	simulator.accepted = time.Time{}
}

// ServeHTTP serves the simulated device protocol.
func (simulator *Simulator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	simulator.mu.Lock()
	defer simulator.mu.Unlock()
	simulator.requests++
	for simulator.unresponsive {
		changed := simulator.changed
		simulator.mu.Unlock()
		select {
		case <-changed:
		case <-r.Context().Done():
			simulator.mu.Lock()
			return
		}
		simulator.mu.Lock()
	}
	if simulator.options.Password != "" && r.Header.Get("Authorization") != "Bearer "+simulator.options.Password {
		http.Error(w, "unauthorized", 401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == "POST" && r.URL.Path == "/configuration":
		var configuration fieldnet.APConfiguration
		if json.NewDecoder(r.Body).Decode(&configuration) != nil {
			http.Error(w, "invalid JSON", 400)
			return
		}
		simulator.configuration = configuration
		simulator.accepted = time.Now()
		simulator.configurations++
		if simulator.options.Log != nil {
			simulator.options.Log.Info("Access point configuration accepted",
				"channel", configuration.Channel,
				"stations", len(configuration.StationConfigurations),
			)
		}
		w.WriteHeader(http.StatusAccepted)
	case r.Method == "GET" && r.URL.Path == "/status":
		state := "ACTIVE"
		if time.Since(simulator.accepted) < simulator.options.Delay {
			state = "CONFIGURING"
		}
		if simulator.options.ForceError {
			state = "ERROR"
		}
		status := fieldnet.APStatus{
			Channel:         simulator.configuration.Channel,
			Status:          state,
			StationStatuses: map[string]*fieldnet.APStationStatus{},
		}
		for name, station := range simulator.configuration.StationConfigurations {
			ssid := station.SSID
			if simulator.options.WrongSSID != "" {
				ssid = simulator.options.WrongSSID
			}
			status.StationStatuses[name] = &fieldnet.APStationStatus{
				SSID: ssid,
			}
		}
		_ = json.NewEncoder(w).Encode(status)
	default:
		http.NotFound(w, r)
	}
}
