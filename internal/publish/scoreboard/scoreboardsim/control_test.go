package scoreboardsim

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestControlAPI(t *testing.T) {
	simulator := New(Options{})
	handler := simulator.ControlHandler()
	for _, path := range []string{"/health", "/state"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 200 || !json.Valid(response.Body.Bytes()) {
			t.Fatalf("%s: %s", path, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("POST", "/fault", strings.NewReader("{\"down\":true,\"latencyMs\":1,\"status\":401,\"code\":\"unauthorized\"}")))
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	response = httptest.NewRecorder()
	simulator.ServeHTTP(response, httptest.NewRequest("GET", "/", nil))
	if response.Code != 503 {
		t.Fatal(response.Code)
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
