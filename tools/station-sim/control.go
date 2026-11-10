package main

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/coder/websocket"
	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
	"github.com/penguin04172/rallypilot-fms/internal/stationnode"
)

type stationFaults struct {
	mutex                           sync.Mutex
	silent, disconnected, connected bool
	station                         string
	buttons                         stationnode.Buttons
	socket                          *websocket.Conn
}

func newStationFaults() *stationFaults {
	return &stationFaults{buttons: stationnode.Buttons{Connected: true}}
}
func (faults *stationFaults) handler() http.Handler {
	state := func() any {
		faults.mutex.Lock()
		defer faults.mutex.Unlock()
		return map[string]any{"station": faults.station, "connected": faults.connected, "silent": faults.silent, "disconnected": faults.disconnected, "buttons": faults.buttons}
	}
	return simcontrol.Handler(state, func(body json.RawMessage) error {
		var change struct {
			Silent       *bool
			Disconnected *bool
			PressEStop   *bool
			ReleaseEStop *bool
			PressAStop   *bool
			ReleaseAStop *bool
		}
		if err := simcontrol.Parse(body, &change); err != nil {
			return err
		}
		faults.mutex.Lock()
		defer faults.mutex.Unlock()
		if change.Silent != nil {
			faults.silent = *change.Silent
		}
		if change.Disconnected != nil {
			faults.disconnected = *change.Disconnected
			if faults.disconnected && faults.socket != nil {
				faults.socket.CloseNow()
			}
		}
		if change.PressEStop != nil && *change.PressEStop && !faults.buttons.EStopPressed {
			faults.buttons.EStopPressed = true
			faults.buttons.EStopPresses++
		}
		if change.ReleaseEStop != nil && *change.ReleaseEStop {
			faults.buttons.EStopPressed = false
		}
		if change.PressAStop != nil && *change.PressAStop && !faults.buttons.AStopPressed {
			faults.buttons.AStopPressed = true
			faults.buttons.AStopPresses++
		}
		if change.ReleaseAStop != nil && *change.ReleaseAStop {
			faults.buttons.AStopPressed = false
		}
		return nil
	}, func() {
		faults.mutex.Lock()
		defer faults.mutex.Unlock()
		faults.silent = false
		faults.disconnected = false
		faults.buttons.EStopPressed = false
		faults.buttons.AStopPressed = false
	})
}
