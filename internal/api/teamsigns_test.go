package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/teamsign"
	"github.com/penguin04172/rallypilot-fms/internal/teamsign/agentsim"
)

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func startAgent(t *testing.T, h *harness, code, device string) *agentsim.Agent {
	t.Helper()
	return runAgent(t, &agentsim.Agent{
		FMS: h.url, Code: code, DeviceID: device, Hostname: device, StatusEvery: 50 * time.Millisecond,
		Sound: teamsign.Sound{Enabled: true, Volume: 80},
	})
}

func runAgent(t *testing.T, agent *agentsim.Agent) *agentsim.Agent {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		agent.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return agent
}

func TestTeamsignPairAssignButtonsAndUnpair(t *testing.T) {
	h := newHarness(t)
	hub := teamsign.NewHub(&teamsign.Store{Database: h.server.DB.(*sql.DB)}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.server.Teamsigns = hub
	admin := h.login(t, "root")

	first := startAgent(t, h, "ABCD", "board-1")
	waitUntil(t, "pending code", func() bool {
		_, body := h.do(t, admin, http.MethodGet, "/api/v1/teamsigns", "")
		return strings.Contains(body, `"code":"ABCD"`) && strings.Contains(body, `"deviceId":"board-1"`)
	})
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/pair", `{"code":"abcd","name":"Sign A","station":"R1"}`, http.StatusOK)
	waitUntil(t, "assignment", func() bool {
		return first.Summary() == `{"name":"Sign A","paired":true,"station":"R1","unpaired":false}`
	})

	// The buttons count only once the board reports them.
	waitUntil(t, "healthy buttons", func() bool { return !hub.Buttons()[field.R1].Healthy })
	first.Lock()
	first.Buttons = teamsign.Buttons{Connected: true, EStopPresses: 3}
	first.Unlock()
	waitUntil(t, "healthy buttons", func() bool { return hub.Buttons()[field.R1].Healthy })
	first.Lock()
	first.Buttons.EStopPresses = 5
	first.Unlock()
	waitUntil(t, "two presses", func() bool { return hub.Buttons()[field.R1].EStopPresses == 2 })
	// A restarted agent counts from zero again; that is not a press.
	first.Lock()
	first.Buttons.EStopPresses = 0
	first.Unlock()
	first.Restart()
	time.Sleep(200 * time.Millisecond)
	first.Lock()
	first.Buttons.EStopPresses = 1
	first.Unlock()
	waitUntil(t, "one more press", func() bool { return hub.Buttons()[field.R1].EStopPresses == 3 })

	// Two signs cannot share a station.
	second := startAgent(t, h, "WXYZ", "board-2")
	waitUntil(t, "second pending", func() bool {
		_, body := h.do(t, admin, http.MethodGet, "/api/v1/teamsigns", "")
		return strings.Contains(body, `"code":"WXYZ"`)
	})
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/pair", `{"code":"WXYZ","name":"Sign B","station":"R1"}`, http.StatusConflict)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/pair", `{"code":"WXYZ","name":"Sign B","station":"B1"}`, http.StatusOK)
	waitUntil(t, "second assignment", func() bool { return strings.Contains(second.Summary(), `"station":"B1"`) })

	body := h.wantStatus(t, admin, http.MethodGet, "/api/v1/teamsigns", "", http.StatusOK)
	var listing struct {
		Signs []teamsign.View `json:"signs"`
	}
	if err := json.Unmarshal([]byte(body), &listing); err != nil || len(listing.Signs) != 2 {
		t.Fatalf("listing %s, %v", body, err)
	}
	signA := listing.Signs[1].ID
	if listing.Signs[0].Station == "R1" {
		signA = listing.Signs[0].ID
	}

	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/identify", `{"seconds":10}`, http.StatusNoContent)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/force-screen", `{"screen":"blank"}`, http.StatusNoContent)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/force-screen", `{"screen":"disco"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/display-power", `{"output":"DSI-1","on":false}`, http.StatusNoContent)
	waitUntil(t, "commands", func() bool {
		return first.Last("identify") != nil && first.Last("forceScreen") != nil && first.Last("set") != nil
	})

	// Match sounds: the volume and the switch go out alone or together.
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/brightness", `{"brightness":60}`, http.StatusNoContent)
	waitUntil(t, "brightness", func() bool { return first.Last("set")["brightness"] == float64(60) })
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/sound", `{"volume":55}`, http.StatusNoContent)
	waitUntil(t, "volume", func() bool {
		set := first.Last("set")
		_, switched := set["matchSounds"]
		return set["volume"] == float64(55) && !switched
	})
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/sound", `{"enabled":false,"volume":40}`, http.StatusNoContent)
	waitUntil(t, "volume and switch", func() bool {
		set := first.Last("set")
		return set["volume"] == float64(40) && set["matchSounds"] == false
	})
	for _, bad := range []string{`{}`, `{"volume":101}`, `{"volume":-1}`, `{"enabled":true,"volume":200}`} {
		h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/sound", bad, http.StatusUnprocessableEntity)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/sound", `{"enabled":"yes"}`, http.StatusBadRequest)
	// The listing carries the setting the sign reports back.
	waitUntil(t, "reported sound", func() bool {
		_, body := h.do(t, admin, http.MethodGet, "/api/v1/teamsigns", "")
		return strings.Contains(body, `"sound":{"enabled":false,"volume":40}`) && strings.Contains(body, `"sound"]`)
	})
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/test-sound", `{"sound":"endgame"}`, http.StatusNoContent)
	waitUntil(t, "test sound", func() bool { return first.Last("testSound")["sound"] == "endgame" })
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/test-sound", `{"sound":"disco"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+"/test-sound", `{}`, http.StatusUnprocessableEntity)

	// Moving a sign tells its agent at once.
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/teamsigns/"+signA, `{"name":"Sign A","station":"R3"}`, http.StatusOK)
	waitUntil(t, "new station", func() bool { return strings.Contains(first.Summary(), `"station":"R3"`) })

	// Unpairing tells the agent, closes it, and its token stops working.
	h.wantStatus(t, admin, http.MethodDelete, "/api/v1/teamsigns/"+signA, "", http.StatusNoContent)
	waitUntil(t, "unpaired", func() bool {
		return strings.Contains(first.Summary(), `"unpaired":true`) && first.Last("unpaired") != nil
	})

	// An offline or unknown sign takes no settings.
	for _, path := range []string{"/brightness", "/sound", "/test-sound"} {
		body := map[string]string{"/brightness": `{"brightness":50}`, "/sound": `{"volume":50}`, "/test-sound": `{"sound":"auto"}`}[path]
		h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+signA+path, body, http.StatusConflict)
	}

	scorer := h.login(t, "scorer")
	h.wantStatus(t, scorer, http.MethodGet, "/api/v1/teamsigns", "", http.StatusForbidden)
	h.wantStatus(t, scorer, http.MethodPost, "/api/v1/teamsigns/"+signA+"/sound", `{"volume":50}`, http.StatusForbidden)
	h.wantStatus(t, scorer, http.MethodPost, "/api/v1/teamsigns/"+signA+"/test-sound", `{"sound":"auto"}`, http.StatusForbidden)
}

func TestTeamsignWithoutSound(t *testing.T) {
	h := newHarness(t)
	hub := teamsign.NewHub(&teamsign.Store{Database: h.server.DB.(*sql.DB)}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.server.Teamsigns = hub
	admin := h.login(t, "root")

	agent := runAgent(t, &agentsim.Agent{
		FMS: h.url, Code: "MNPQ", DeviceID: "quiet", Hostname: "quiet", StatusEvery: 50 * time.Millisecond, NoSound: true,
	})
	waitUntil(t, "pending code", func() bool {
		_, body := h.do(t, admin, http.MethodGet, "/api/v1/teamsigns", "")
		return strings.Contains(body, `"code":"MNPQ"`) && strings.Contains(body, `"capabilities"`)
	})
	body := h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/pair", `{"code":"MNPQ","name":"Quiet","station":"B2"}`, http.StatusOK)
	var sign teamsign.Sign
	if err := json.Unmarshal([]byte(body), &sign); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "assignment", func() bool { return strings.Contains(agent.Summary(), `"station":"B2"`) })

	// Without the capability the sign gets no sound messages; brightness still works.
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+sign.ID+"/sound", `{"enabled":true}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+sign.ID+"/test-sound", `{"sound":"auto"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teamsigns/"+sign.ID+"/brightness", `{"brightness":20}`, http.StatusNoContent)
	waitUntil(t, "brightness", func() bool { return agent.Last("set") != nil })
	if agent.Last("testSound") != nil || agent.Last("set")["volume"] != nil {
		t.Fatal("a sign without sound heard a sound message")
	}
	_, listing := h.do(t, admin, http.MethodGet, "/api/v1/teamsigns", "")
	if strings.Contains(listing, `"sound"`) {
		t.Fatalf("a sign without sound reports it: %s", listing)
	}
}
