package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestDiagnosticsAreForFieldStaff(t *testing.T) {
	h := newHarness(t)
	admin := h.login(t, "root")
	body := h.wantStatus(t, admin, http.MethodGet, "/api/v1/diagnostics", "", http.StatusOK)
	for _, field := range []string{`"goroutines"`, `"heapMB"`, `"fieldStreams":0`} {
		if !strings.Contains(body, field) {
			t.Errorf("diagnostics lack %s: %s", field, body)
		}
	}
	h.wantStatus(t, h.login(t, "referee"), http.MethodGet, "/api/v1/diagnostics", "", http.StatusForbidden)
	h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/diagnostics", "", http.StatusUnauthorized)
}
