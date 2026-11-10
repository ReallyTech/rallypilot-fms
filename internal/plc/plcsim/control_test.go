package plcsim

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestControlAPI(t *testing.T) {
	simulator, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer simulator.Close()
	handler := simulator.ControlHandler(map[string]int{"balls": 0}, nil)
	for _, path := range []string{"/health", "/state"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 200 || !json.Valid(response.Body.Bytes()) {
			t.Fatalf("%s: %s", path, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("POST", "/fault", strings.NewReader("{\"fieldEStop\":true,\"station\":2,\"eStop\":true,\"aStop\":true,\"healthy\":false,\"unresponsive\":true,\"latencyMs\":5}")))
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	simulator.AddToRegister(0, 3)
	if simulator.registers[0] != 3 || !simulator.hang || simulator.inputs[15] {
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
