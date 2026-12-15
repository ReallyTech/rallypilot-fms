package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/fielddevices"
	"github.com/penguin04172/rallypilot-fms/internal/fieldnet"
	"github.com/penguin04172/rallypilot-fms/internal/nexus"
	"github.com/penguin04172/rallypilot-fms/internal/plc"
	"github.com/penguin04172/rallypilot-fms/internal/recording"
)

type statusDevices struct{ status fielddevices.Status }

func (d statusDevices) Apply(context.Context, event.FieldDevices) error         { return nil }
func (d statusDevices) Status() any                                             { return d.status }
func (d statusDevices) Test(context.Context, string, *event.FieldDevices) error { return nil }

type statusRecording struct{ status recording.Status }

func (r statusRecording) Settings(context.Context) (recording.Settings, error) {
	return recording.Settings{}, nil
}
func (r statusRecording) SaveSettings(context.Context, recording.Settings) error { return nil }
func (r statusRecording) Status() recording.Status                               { return r.status }
func (r statusRecording) Reconnect()                                             {}
func (r statusRecording) ApplyCanvas(context.Context) error                      { return nil }
func (r statusRecording) Files(context.Context) ([]recording.File, error)        { return nil, nil }

type statusNexus struct{ status nexus.Status }

func (n statusNexus) Settings(context.Context) (nexus.Settings, error)   { return nexus.Settings{}, nil }
func (n statusNexus) SaveSettings(context.Context, nexus.Settings) error { return nil }
func (n statusNexus) Status() nexus.Status                               { return n.status }
func (n statusNexus) Refresh()                                           {}
func (n statusNexus) Public(context.Context) (nexus.Public, error)       { return nexus.Public{}, nil }
func (n statusNexus) LineupChangedByHand(context.Context, string) (bool, error) {
	return false, nil
}
func (n statusNexus) FollowNexusLineup(context.Context, string) error { return nil }

func TestServiceStatusGivesEachServiceALevel(t *testing.T) {
	h := newHarness(t)
	h.server.FieldDevices = statusDevices{status: fielddevices.Status{
		Network: fieldnet.Status{
			AccessPoint: fieldnet.DeviceStatus{Enabled: true, State: "ok"},
			Router:      fieldnet.DeviceStatus{Enabled: true, State: "error", Error: "Router: sign-in failed"},
		},
		PLC: plc.Status{Enabled: true, Connected: false, Error: "dial tcp 10.0.100.40:502: i/o timeout"},
	}}
	h.server.Recording = statusRecording{status: recording.Status{Enabled: true, Connected: true, Stage: recording.StageReady}}
	h.server.Nexus = statusNexus{status: nexus.Status{
		Enabled: true, Reading: true, LastFetchMs: 5,
		AutoQueue: nexus.AutoQueueStatus{Enabled: true, Declined: true, Reply: "no match was on deck", AtMs: 9},
	}}
	admin := h.login(t, "root")
	body := h.wantStatus(t, admin, http.MethodGet, "/api/v1/services/status", "", http.StatusOK)
	var reply struct {
		Services []serviceStatus `json:"services"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatal(err)
	}
	byID := map[string]serviceStatus{}
	for _, service := range reply.Services {
		byID[service.ID] = service
	}
	for _, want := range []struct{ id, level, state string }{
		{"network", levelBad, "error"},
		{"plc", levelBad, "disconnected"},
		{"stations", levelOff, "off"},
		{"scoreboard", levelOff, "off"},
		{"obs", levelOK, "ready"},
		// Nexus declining to move queuing on is not a fault.
		{"nexus", levelOK, "ok"},
	} {
		got := byID[want.id]
		if got.Level != want.level || got.State != want.state {
			t.Errorf("%s: %s/%s, want %s/%s", want.id, got.Level, got.State, want.level, want.state)
		}
	}
	if byID["network"].Detail != "Router: sign-in failed" || len(byID["network"].Actions) == 0 {
		t.Errorf("network %+v", byID["network"])
	}

	referee := h.login(t, "referee")
	h.wantStatus(t, referee, http.MethodGet, "/api/v1/services/status", "", http.StatusForbidden)
}
