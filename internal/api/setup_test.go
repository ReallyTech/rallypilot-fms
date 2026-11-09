package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSetupRoutesRegister(t *testing.T) {
	server := &Server{}
	mux := http.NewServeMux()
	server.routeSetup(mux)
	for _, endpoint := range []string{"/api/v1/setup/matches", "/api/v1/setup/activation"} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest("GET", endpoint, nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s: %d", endpoint, response.Code)
		}
	}
}
