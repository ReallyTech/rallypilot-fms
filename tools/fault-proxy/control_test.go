package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestControlAPI(t *testing.T) {
	simulator := newProxy()
	handler := simulator.handler()
	for _, path := range []string{"/health", "/state"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 200 || !json.Valid(response.Body.Bytes()) {
			t.Fatalf("%s: %s", path, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("POST", "/fault", strings.NewReader("{\"mode\":\"blackhole\",\"latencyMs\":5,\"lossPercent\":100}")))
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	if simulator.mode != "blackhole" || simulator.loss != 100 {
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
