package dssim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

// Status describes a detached snapshot of one Driver Station.
type Status struct {
	Team           int     `json:"team"`
	Connected      bool    `json:"connected"`
	RobotLinked    bool    `json:"robotLinked"`
	LastControl    Control `json:"lastControl"`
	PacketsSent    uint64  `json:"packetsSent"`
	PacketsDropped uint64  `json:"packetsDropped"`
}

// Status returns a consistent copy of the simulator state.
func (s *Sim) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{s.cfg.Team, s.connected, s.robotLinked, s.last, s.packetsSent, s.packetsDropped}
}

// SetConnected permits reconnection or immediately closes the current connection.
func (s *Sim) SetConnected(value bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disconnected = !value
	if !value && s.connection != nil {
		s.connection.Close()
	}
}

// SetPacketLoss sets the fraction of outgoing UDP packets dropped.
func (s *Sim) SetPacketLoss(value float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.packetLoss = value
}

// SetLatency delays UDP status packets.
func (s *Sim) SetLatency(value time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latency = value
}

// SetBatteryVolts changes reported robot voltage.
func (s *Sim) SetBatteryVolts(value float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batteryVolts = value
}

// SetReportedMode overrides the TCP log status, or uses actual control state.
func (s *Sim) SetReportedMode(value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reportedMode = value
}
func (s *Sim) logPacket() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := byte(0x08)
	mode := s.reportedMode
	if mode == "actual" {
		if s.last.Enabled {
			mode = "teleop"
			if s.last.Auto {
				mode = "auto"
			}
		}
	}
	if mode == "auto" {
		status = 0x10
	}
	if mode == "teleop" {
		status = 0x20
	}
	return []byte{0, 7, 22, 0, 0, 0, 0, 0, status}
}

// ControlHandler controls a collection of simulated teams.
func ControlHandler(simulators []*Sim) http.Handler {
	state := func() any {
		statuses := make([]Status, 0, len(simulators))
		for _, simulator := range simulators {
			statuses = append(statuses, simulator.Status())
		}
		return map[string]any{"teams": statuses}
	}
	reset := func() {
		for _, simulator := range simulators {
			simulator.SetConnected(true)
			simulator.SetRobotLinked(true)
			simulator.SetPacketLoss(0)
			simulator.SetLatency(0)
			simulator.SetBatteryVolts(12.5)
			simulator.SetReportedMode("actual")
		}
	}
	return simcontrol.Handler(state, func(body json.RawMessage) error {
		var fault struct {
			Team         int
			Connected    *bool
			RobotLinked  *bool
			PacketLoss   *float64
			LatencyMs    *int
			BatteryVolts *float64
			ReportedMode *string
		}
		if err := simcontrol.Parse(body, &fault); err != nil {
			return err
		}
		if fault.PacketLoss != nil && (*fault.PacketLoss < 0 || *fault.PacketLoss > 1) {
			return fmt.Errorf("packetLoss must be between 0 and 1")
		}
		if fault.LatencyMs != nil && *fault.LatencyMs < 0 {
			return fmt.Errorf("latencyMs must be nonnegative")
		}
		if fault.BatteryVolts != nil && (*fault.BatteryVolts < 0 || *fault.BatteryVolts >= 256) {
			return fmt.Errorf("batteryVolts must be between 0 and 256")
		}
		if fault.ReportedMode != nil {
			switch *fault.ReportedMode {
			case "actual", "auto", "teleop", "disabled":
			default:
				return fmt.Errorf("invalid reportedMode")
			}
		}
		found := false
		for _, simulator := range simulators {
			if fault.Team != 0 && simulator.cfg.Team != fault.Team {
				continue
			}
			found = true
			if fault.Connected != nil {
				simulator.SetConnected(*fault.Connected)
			}
			if fault.RobotLinked != nil {
				simulator.SetRobotLinked(*fault.RobotLinked)
			}
			if fault.PacketLoss != nil {
				simulator.SetPacketLoss(*fault.PacketLoss)
			}
			if fault.LatencyMs != nil {
				simulator.SetLatency(time.Duration(*fault.LatencyMs) * time.Millisecond)
			}
			if fault.BatteryVolts != nil {
				simulator.SetBatteryVolts(*fault.BatteryVolts)
			}
			if fault.ReportedMode != nil {
				simulator.SetReportedMode(*fault.ReportedMode)
			}
		}
		if !found {
			return fmt.Errorf("unknown team")
		}
		return nil
	}, reset)
}
