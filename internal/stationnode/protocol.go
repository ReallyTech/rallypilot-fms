// Package stationnode authenticates station screens and caches physical buttons.
package stationnode

import (
	"encoding/json"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
)

// Buttons contains physical button health, levels, and counters.
type Buttons struct {
	Connected    bool   `json:"connected"`
	EStopPressed bool   `json:"eStopPressed"`
	AStopPressed bool   `json:"aStopPressed"`
	EStopPresses uint32 `json:"eStopPresses"`
	AStopPresses uint32 `json:"aStopPresses"`
}

// Report contains a hardware report sent by a node.
type Report struct {
	Type     string  `json:"type"`
	Seq      uint32  `json:"seq"`
	Buttons  Buttons `json:"buttons"`
	Software string  `json:"software"`
}

// Message contains a server message sent to a station node.
type Message struct {
	Type     string          `json:"type"`
	Token    string          `json:"token,omitempty"`
	NodeID   string          `json:"nodeId,omitempty"`
	Station  string          `json:"station,omitempty"`
	Snapshot *arena.Snapshot `json:"snapshot,omitempty"`
}

// DecodeReport requires the complete hardware report so missing counters cannot
// masquerade as a Pico reboot.
func DecodeReport(data []byte) (Report, error) {
	var report Report
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return report, ErrInvalid
	}
	for _, name := range []string{"type", "seq", "buttons", "software"} {
		if len(fields[name]) == 0 || string(fields[name]) == "null" {
			return report, ErrInvalid
		}
	}
	var buttons map[string]json.RawMessage
	if json.Unmarshal(fields["buttons"], &buttons) != nil {
		return report, ErrInvalid
	}
	for _, name := range []string{"connected", "eStopPressed", "aStopPressed", "eStopPresses", "aStopPresses"} {
		if len(buttons[name]) == 0 || string(buttons[name]) == "null" {
			return report, ErrInvalid
		}
	}
	if json.Unmarshal(data, &report) != nil {
		return report, ErrInvalid
	}
	return report, nil
}
