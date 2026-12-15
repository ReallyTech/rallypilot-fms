package api

import (
	"net/http"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/fielddevices"
	"github.com/penguin04172/rallypilot-fms/internal/fieldnet"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
	"github.com/penguin04172/rallypilot-fms/internal/recording"
)

// Service health levels, as the console colours them.
const (
	levelOK   = "ok"   // Working.
	levelWarn = "warn" // Working, but worth a look.
	levelBad  = "bad"  // Not working; it also joins the top bar warnings.
	levelOff  = "off"  // Not used at this event.
)

// Service groups.
const (
	groupField      = "field"
	groupUpload     = "upload"
	groupAutomation = "automation"
)

// Actions the status page offers. Each only retries; none changes a setting.
const (
	actionResetNetwork = "reset_network"
	actionTest         = "test"
	actionResend       = "resend"
	actionReconnect    = "reconnect"
	actionRefresh      = "refresh"
)

// serviceStatus is one service on the status strip and page. State is a short
// code the console words; Detail is the English error, which it translates.
type serviceStatus struct {
	ID            string `json:"id"`
	Group         string `json:"group"`
	Level         string `json:"level"`
	State         string `json:"state"`
	Detail        string `json:"detail,omitempty"`
	Count         int    `json:"count,omitempty"`
	LastSuccessMs int64  `json:"lastSuccessMs,omitempty"`
	// NextAttemptMs is when a failed upload is tried again.
	NextAttemptMs int64    `json:"nextAttemptMs,omitempty"`
	Actions       []string `json:"actions,omitempty"`
}

func (s *Server) routeServices(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/services/status", s.requireRole(s.handleServiceStatus,
		auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper))
}

func (s *Server) handleServiceStatus(w http.ResponseWriter, r *http.Request, _ auth.User) {
	services := []serviceStatus{}
	services = append(services, s.fieldServices(r)...)
	services = append(services, s.uploadServices(r)...)
	services = append(services, s.automationServices()...)
	history := s.serviceHistory.observe(time.Now(), services)
	writeJSON(w, http.StatusOK, map[string]any{"services": services, "history": history})
}

func (s *Server) fieldServices(r *http.Request) []serviceStatus {
	var list []serviceStatus
	// The arena publishes its first snapshot once it runs.
	var snapshot *arena.Snapshot
	if s.Arena != nil {
		snapshot = s.Arena.Snapshot()
	}
	if snapshot == nil {
		snapshot = &arena.Snapshot{NoDriverStations: true}
	}

	ds := serviceStatus{ID: "ds", Group: groupField, Level: levelOK, State: "ok"}
	switch {
	case snapshot.NoDriverStations:
		ds.Level, ds.State = levelOff, "off"
	case !snapshot.Service.Ready:
		ds.Level, ds.State, ds.Detail = levelBad, "not_ready", snapshot.Service.Error
	case snapshot.Service.Warning != "":
		ds.Level, ds.State, ds.Detail = levelWarn, "warning", snapshot.Service.Warning
	}
	list = append(list, ds)

	var devices fielddevices.Status
	haveDevices := false
	if s.FieldDevices != nil {
		devices, haveDevices = s.FieldDevices.Status().(fielddevices.Status)
	}
	network := serviceStatus{ID: "network", Group: groupField, Level: levelOff, State: "off"}
	if haveDevices {
		network = networkService(devices.Network)
	}
	if snapshot.NetworkError != "" {
		network.Level, network.State, network.Detail = levelBad, "error", snapshot.NetworkError
	}
	if network.Level != levelOff {
		network.Actions = []string{actionResetNetwork, actionTest}
	}
	list = append(list, network)

	plc := serviceStatus{ID: "plc", Group: groupField, Level: levelOff, State: "off"}
	if haveDevices && devices.PLC.Enabled {
		plc.Actions = []string{actionTest}
		plc.LastSuccessMs = unixMilli(devices.PLC.LastGoodAt.UnixMilli())
		switch {
		case !devices.PLC.Connected:
			plc.Level, plc.State, plc.Detail = levelBad, "disconnected", devices.PLC.Error
		case !devices.PLC.Healthy:
			plc.Level, plc.State, plc.Detail = levelBad, "unhealthy", devices.PLC.Error
		default:
			plc.Level, plc.State = levelOK, "ok"
		}
	}
	list = append(list, plc)

	stations := serviceStatus{ID: "stations", Group: groupField, Level: levelOff, State: "off"}
	if s.StationNodes != nil {
		if nodes, _, err := s.StationNodes.List(r.Context()); err == nil && len(nodes) > 0 {
			offline := 0
			for _, node := range nodes {
				if !node.Online {
					offline++
				}
			}
			stations.Level, stations.State, stations.Count = levelOK, "ok", len(nodes)
			if offline > 0 {
				stations.Level, stations.State, stations.Count = levelWarn, "offline", offline
			}
		}
	}
	list = append(list, stations)
	list = append(list, s.teamsignService(r))
	return list
}

// teamsignService counts the assigned team signs that are offline or silent.
func (s *Server) teamsignService(r *http.Request) serviceStatus {
	service := serviceStatus{ID: "teamsigns", Group: groupField, Level: levelOff, State: "off"}
	if s.Teamsigns == nil {
		return service
	}
	signs, _, err := s.Teamsigns.List(r.Context())
	if err != nil {
		return service
	}
	assigned, missing := 0, 0
	for _, sign := range signs {
		if sign.Station == "" {
			continue
		}
		assigned++
		if !sign.Online || !sign.Fresh {
			missing++
		}
	}
	if assigned == 0 {
		return service
	}
	service.Level, service.State, service.Count = levelOK, "ok", assigned
	if missing > 0 {
		service.Level, service.State, service.Count = levelWarn, "offline", missing
	}
	return service
}

// unixMilli leaves out Go's zero time, which is long before any real event.
func unixMilli(ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	return ms
}

// networkService combines the access point and the router: the worse one sets
// the level, and its error is the detail.
func networkService(network fieldnet.Status) serviceStatus {
	service := serviceStatus{ID: "network", Group: groupField, Level: levelOff, State: "off"}
	rank := map[string]int{levelOff: 0, levelOK: 1, levelWarn: 2, levelBad: 3}
	for _, device := range []fieldnet.DeviceStatus{network.AccessPoint, network.Router} {
		if !device.Enabled {
			continue
		}
		level, state := levelOK, "ok"
		switch device.State {
		case "error":
			level, state = levelBad, "error"
		case "configuring", "unknown":
			level, state = levelWarn, "configuring"
		}
		if rank[level] > rank[service.Level] {
			service.Level, service.State, service.Detail = level, state, device.Error
		}
	}
	return service
}

func (s *Server) uploadServices(r *http.Request) []serviceStatus {
	targets := map[string]publish.TargetStatus{}
	if s.Publishing != nil {
		if statuses, err := s.Publishing.Status(r.Context()); err == nil {
			for _, target := range statuses {
				targets[target.Name] = target
			}
		}
	}
	var list []serviceStatus
	for _, name := range []string{publish.TargetScoreboard, publish.TargetTBA} {
		service := serviceStatus{ID: name, Group: groupUpload, Level: levelOff, State: "off"}
		if target, ok := targets[name]; ok && target.Enabled {
			service.Actions = []string{actionResend}
			// The upload worker keeps Unix seconds.
			service.LastSuccessMs = unixMilli(target.LastSuccessAt * 1000)
			service.NextAttemptMs = unixMilli(target.NextAttemptAt * 1000)
			// Count says how many matches the site is behind.
			service.Count = target.BehindMatches
			switch {
			case target.Stopped:
				service.Level, service.State, service.Detail = levelBad, "stopped", target.LastError
			case target.LastError != "":
				service.Level, service.State, service.Detail = levelWarn, "retrying", target.LastError
			case target.Pending:
				service.Level, service.State = levelOK, "pending"
			default:
				service.Level, service.State = levelOK, "ok"
			}
		}
		list = append(list, service)
	}
	return list
}

func (s *Server) automationServices() []serviceStatus {
	obs := serviceStatus{ID: "obs", Group: groupAutomation, Level: levelOff, State: "off"}
	if s.Recording != nil {
		status := s.Recording.Status()
		if status.Enabled {
			obs.Actions = []string{actionReconnect}
			switch {
			case !status.Connected:
				obs.Level, obs.State, obs.Detail = levelBad, "disconnected", status.Error
			case status.Error != "":
				obs.Level, obs.State, obs.Detail = levelBad, "error", status.Error
			case status.Warning != "":
				obs.Level, obs.State, obs.Detail = levelWarn, "warning", status.Warning
			default:
				obs.Level, obs.State = levelOK, string(status.Stage)
				if status.Stage == "" {
					obs.State = string(recording.StageIdle)
				}
			}
		}
	}

	nexusService := serviceStatus{ID: "nexus", Group: groupAutomation, Level: levelOff, State: "off"}
	if s.Nexus != nil {
		status := s.Nexus.Status()
		if status.Enabled {
			nexusService.LastSuccessMs = status.LastFetchMs
			if status.Reading {
				nexusService.Actions = []string{actionRefresh}
			}
			queue := status.AutoQueue
			switch {
			case status.FetchError != "":
				nexusService.Level, nexusService.State, nexusService.Detail = levelBad, "fetch_error", status.FetchError
			case queue.AtMs != 0 && !queue.OK && !queue.Declined:
				nexusService.Level, nexusService.State, nexusService.Detail = levelBad, "auto_queue_failed", queue.Reply
			case status.Lineup.State == "error":
				nexusService.Level, nexusService.State, nexusService.Detail = levelWarn, "lineup_error", status.Lineup.Message
			default:
				nexusService.Level, nexusService.State = levelOK, "ok"
			}
		}
	}
	return []serviceStatus{obs, nexusService}
}
