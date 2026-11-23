package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/telemetry"
)

// fakeTelemetry serves one recorded test match and one summary for team 254.
type fakeTelemetry struct{}

func (fakeTelemetry) WriteCSV(context.Context, io.Writer, telemetry.MatchRef) error { return nil }

func (fakeTelemetry) WriteScoreCSV(context.Context, io.Writer, telemetry.MatchRef) error {
	return nil
}

func (fakeTelemetry) Recordings(context.Context) ([]telemetry.Recording, error) {
	return []telemetry.Recording{{Key: "test-1800000000", PlayNumber: 0, DurationMs: 150000}}, nil
}

func (fakeTelemetry) Play(_ context.Context, m telemetry.MatchRef) (telemetry.PlayLog, error) {
	if m.Key != "test-1800000000" {
		return telemetry.PlayLog{}, telemetry.ErrNoData
	}
	return telemetry.PlayLog{Recording: telemetry.Recording{Key: m.Key, PlayNumber: m.PlayNumber}}, nil
}

func (fakeTelemetry) TeamPlays(_ context.Context, team int) ([]telemetry.TeamPlay, error) {
	return []telemetry.TeamPlay{{Key: "test-1800000000", Station: "R1", RobotDrops: team}}, nil
}

func TestMatchLogsAreForFieldStaff(t *testing.T) {
	h := newHarness(t)
	h.server.Telemetry = fakeTelemetry{}
	for _, path := range []string{"/api/v1/match-logs", "/api/v1/match-logs/test-1800000000/0", "/api/v1/team-logs/254"} {
		if code, _ := h.do(t, h.login(t, "referee"), http.MethodGet, path, ""); code != http.StatusForbidden {
			t.Errorf("referee reads %s: %d", path, code)
		}
		if code, _ := h.do(t, newClient(t), http.MethodGet, path, ""); code != http.StatusUnauthorized {
			t.Errorf("anonymous reads %s: %d", path, code)
		}
	}

	admin := h.login(t, "root")
	code, body := h.do(t, admin, http.MethodGet, "/api/v1/match-logs", "")
	if code != http.StatusOK || !strings.Contains(body, `"label":"Test"`) || !strings.Contains(body, `"durationMs":150000`) {
		t.Fatalf("list: %d %s", code, body)
	}
	code, body = h.do(t, admin, http.MethodGet, "/api/v1/match-logs/test-1800000000/0", "")
	if code != http.StatusOK || !strings.Contains(body, `"label":"Test"`) || !strings.Contains(body, `"stations":`) {
		t.Fatalf("play: %d %s", code, body)
	}
	if code, _ := h.do(t, admin, http.MethodGet, "/api/v1/match-logs/qm1/1", ""); code != http.StatusNotFound {
		t.Errorf("missing play: %d", code)
	}
	if code, _ := h.do(t, admin, http.MethodGet, "/api/v1/match-logs/qm1/x", ""); code != http.StatusBadRequest {
		t.Errorf("bad play number: %d", code)
	}
	code, body = h.do(t, admin, http.MethodGet, "/api/v1/team-logs/254", "")
	if code != http.StatusOK || !strings.Contains(body, `"robotDrops":254`) || !strings.Contains(body, `"station":"R1"`) {
		t.Fatalf("team: %d %s", code, body)
	}
	if code, _ := h.do(t, admin, http.MethodGet, "/api/v1/team-logs/abc", ""); code != http.StatusBadRequest {
		t.Errorf("bad team: %d", code)
	}
}
