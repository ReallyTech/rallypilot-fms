package api

import (
	"net/http"
	"runtime"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/diag"
	"github.com/penguin04172/rallypilot-fms/internal/displays"
)

// SendTiming reports how regularly Driver Station control packets leave.
// *ds.Server satisfies it.
type SendTiming interface {
	SendIntervals() diag.Summary
}

// bytesPerMegabyte converts memory statistics for the report.
const bytesPerMegabyte = 1 << 20

func (s *Server) routeDiagnostics(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/diagnostics", s.requireRole(s.handleDiagnostics, auth.RoleFTA))
}

// diagnostics is a snapshot of how the server is keeping up, for the FTA and
// for rehearsals. Reading it never touches the control loop.
type diagnostics struct {
	UptimeSeconds   int64                  `json:"uptimeSeconds"`
	Goroutines      int                    `json:"goroutines"`
	HeapMB          float64                `json:"heapMB"`
	GCPauseTotalMs  float64                `json:"gcPauseTotalMs"`
	ControlLoop     *arena.LoopDiagnostics `json:"controlLoop,omitempty"`
	DSControlSend   *diag.Summary          `json:"dsControlSend,omitempty"`
	FieldStreams    int64                  `json:"fieldStreams"`
	DisplaySessions int                    `json:"displaySessions"`
}

// displaySessions counts every browser showing a display.
func displaySessions(byDevice map[string][]displays.Connection) int {
	total := 0
	for _, connections := range byDevice {
		total += len(connections)
	}
	return total
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	report := diagnostics{
		UptimeSeconds:   int64(time.Since(s.startedAt).Seconds()),
		Goroutines:      runtime.NumGoroutine(),
		HeapMB:          float64(memory.HeapAlloc) / bytesPerMegabyte,
		GCPauseTotalMs:  float64(memory.PauseTotalNs) / float64(time.Millisecond),
		FieldStreams:    s.fieldStreams.Load(),
		DisplaySessions: displaySessions(s.displayHub.ByDevice()),
	}
	if s.Arena != nil {
		loop := s.Arena.Diagnostics()
		report.ControlLoop = &loop
	}
	if s.DSTiming != nil {
		send := s.DSTiming.SendIntervals()
		report.DSControlSend = &send
	}
	writeJSON(w, http.StatusOK, report)
}
