package api

import (
	"sync"
	"time"
)

// serviceHistoryLimit is how many changes the status page keeps.
const serviceHistoryLimit = 50

// serviceChange is one service moving to a new state, for the status page's history.
type serviceChange struct {
	AtMs   int64  `json:"atMs"`
	ID     string `json:"id"`
	Level  string `json:"level"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count,omitempty"`
}

// serviceHistory remembers when each service changed state. It learns of changes
// when the status is read, which the console does every few seconds while
// anyone on the field crew is signed in.
type serviceHistory struct {
	mu      sync.Mutex
	last    map[string]string
	changes []serviceChange
}

// observe records the services whose level or state differ from the last reading,
// and returns the changes newest first. A service first seen working is not a change.
func (h *serviceHistory) observe(now time.Time, services []serviceStatus) []serviceChange {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.last == nil {
		h.last = map[string]string{}
	}
	for _, service := range services {
		key := service.Level + "/" + service.State
		previous, seen := h.last[service.ID]
		h.last[service.ID] = key
		if previous == key || (!seen && (service.Level == levelOK || service.Level == levelOff)) {
			continue
		}
		h.changes = append(h.changes, serviceChange{
			AtMs: now.UnixMilli(), ID: service.ID, Level: service.Level, State: service.State,
			Detail: service.Detail, Count: service.Count,
		})
	}
	if extra := len(h.changes) - serviceHistoryLimit; extra > 0 {
		h.changes = append([]serviceChange(nil), h.changes[extra:]...)
	}
	newest := make([]serviceChange, len(h.changes))
	for index, change := range h.changes {
		newest[len(h.changes)-1-index] = change
	}
	return newest
}
