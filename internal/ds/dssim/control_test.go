package dssim

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestControlAPI(t *testing.T) {
	simulator := New(Config{Team: 254})
	handler := ControlHandler([]*Sim{simulator})
	for _, path := range []string{"/health", "/state"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 200 || !json.Valid(response.Body.Bytes()) {
			t.Fatalf("%s: %s", path, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("POST", "/fault", strings.NewReader("{\"team\":254,\"connected\":false,\"robotLinked\":false,\"packetLoss\":1,\"latencyMs\":5,\"batteryVolts\":10,\"reportedMode\":\"auto\"}")))
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	if simulator.Status().RobotLinked {
		t.Fatal("robot still linked")
	}
	if simulator.logPacket()[8] != 0x10 {
		t.Fatal("mode not applied")
	}
	if simulator.statusPacket()[6] != 0 {
		t.Fatal("unlinked battery")
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("POST", "/reset", nil))
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	for _, body := range []string{"{", "null", `{"unknown":true}`, "{} {}"} {
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("POST", "/fault", strings.NewReader(body)))
		if response.Code != 400 {
			t.Fatalf("bad body %s: %d", body, response.Code)
		}
	}
}
