package vh113sim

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
	handler.ServeHTTP(response, httptest.NewRequest("POST", "/fault", strings.NewReader("{\"error\":true,\"delayMs\":5,\"wrongSsid\":\"bad\",\"unresponsive\":true}")))
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	if !simulator.unresponsive || !simulator.options.ForceError || simulator.options.WrongSSID != "bad" {
		t.Fatal("fault not applied")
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
