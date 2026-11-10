package plcsim

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

// SetUnresponsive suppresses responses while continuing to read requests.
func (server *Server) SetUnresponsive(value bool) { server.SetHang(value) }

// SetLatency delays every response.
func (server *Server) SetLatency(value time.Duration) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.latency = value
}

// AddToRegister increments a register atomically, wrapping at 16 bits like the device.
func (server *Server) AddToRegister(address, delta int) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	if address >= 0 && address < len(server.registers) {
		server.registers[address] += uint16(delta)
	}
}

// ControlHandler exposes controls using the supplied register and coil names.
func (server *Server) ControlHandler(registerNames, coilNames map[string]int) http.Handler {
	state := func() any {
		server.mutex.Lock()
		defer server.mutex.Unlock()
		stations := make([]map[string]bool, 6)
		for index := range stations {
			stations[index] = map[string]bool{"eStop": server.inputs[1+2*index], "aStop": server.inputs[2+2*index], "healthy": server.inputs[13+index]}
		}
		coils := map[string]bool{}
		for index, value := range server.coils {
			coils[strconv.Itoa(index)] = value
		}
		named := map[string]bool{}
		for name, address := range coilNames {
			if address >= 0 && address < len(server.coils) {
				named[name] = server.coils[address]
			}
		}
		registers := map[string]uint16{}
		for name, address := range registerNames {
			if address >= 0 && address < len(server.registers) {
				registers[name] = server.registers[address]
			}
		}
		return map[string]any{"fieldEStop": server.inputs[0], "stations": stations, "coils": coils, "namedCoils": named, "registers": registers, "unresponsive": server.hang, "latencyMs": server.latency.Milliseconds(), "requests": server.requests}
	}
	handler := simcontrol.Handler(state, func(body json.RawMessage) error {
		var fault struct {
			FieldEStop   *bool
			Station      *int
			EStop        *bool
			AStop        *bool
			Healthy      *bool
			Unresponsive *bool
			LatencyMs    *int
		}
		if err := simcontrol.Parse(body, &fault); err != nil {
			return err
		}
		if fault.Station != nil && (*fault.Station < 0 || *fault.Station >= 6) {
			return fmt.Errorf("station must be between 0 and 5")
		}
		if fault.Station == nil && (fault.EStop != nil || fault.AStop != nil || fault.Healthy != nil) {
			return fmt.Errorf("station is required for station inputs")
		}
		if fault.LatencyMs != nil && *fault.LatencyMs < 0 {
			return fmt.Errorf("latencyMs must be nonnegative")
		}
		server.mutex.Lock()
		defer server.mutex.Unlock()
		if fault.FieldEStop != nil {
			server.inputs[0] = *fault.FieldEStop
		}
		if fault.Unresponsive != nil {
			server.hang = *fault.Unresponsive
		}
		if fault.LatencyMs != nil {
			server.latency = time.Duration(*fault.LatencyMs) * time.Millisecond
		}
		if fault.Station != nil {
			index := *fault.Station
			if fault.EStop != nil {
				server.inputs[1+2*index] = *fault.EStop
			}
			if fault.AStop != nil {
				server.inputs[2+2*index] = *fault.AStop
			}
			if fault.Healthy != nil {
				server.inputs[13+index] = *fault.Healthy
			}
		}
		return nil
	}, func() {
		server.mutex.Lock()
		defer server.mutex.Unlock()
		server.hang = false
		server.latency = 0
		server.exception = 0
		server.inputs = [inputBlockSize]bool{}
		for index := 13; index < inputBlockSize; index++ {
			server.inputs[index] = true
		}
	})
	mux := http.NewServeMux()
	mux.Handle("/", handler)
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		var change struct {
			Name  string
			Add   *int
			Value *uint16
		}
		if err := simcontrol.Decode(r, &change); err != nil {
			simcontrol.Error(w, err)
			return
		}
		address, ok := registerNames[change.Name]
		if !ok || (change.Add == nil) == (change.Value == nil) {
			simcontrol.Error(w, fmt.Errorf("provide a known register and exactly one of add or value"))
			return
		}
		if change.Add != nil {
			server.AddToRegister(address, *change.Add)
		} else {
			server.SetRegister(address, *change.Value)
		}
		log.Printf("Simulator register changed: name=%s", change.Name)
		simcontrol.JSON(w, state())
	})
	return mux
}
