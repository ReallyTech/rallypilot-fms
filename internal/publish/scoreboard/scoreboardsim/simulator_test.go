package scoreboardsim

import (
	"bytes"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/publish/scoreboard"
)

func TestAuthentication(t *testing.T) {
	now := time.Unix(1762750000, 0)
	simulator := New(Options{EventKey: "test", KeyID: "fms", Secret: "secret", Now: func() time.Time { return now }})
	for _, test := range []struct {
		name, secret string
		status       int
	}{{"valid", "secret", 200}, {"wrong secret", "wrong", 401}} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "/api/fms/v1/events/test/status", bytes.NewReader(nil))
			request.Header.Set("X-Scoreboard-Key-Id", "fms")
			request.Header.Set("X-Scoreboard-Timestamp", "1762750000")
			request.Header.Set("X-Scoreboard-Signature", scoreboard.Signature(test.secret, "GET", request.URL.RequestURI(), "1762750000", nil))
			recorder := httptest.NewRecorder()
			simulator.ServeHTTP(recorder, request)
			if recorder.Code != test.status {
				t.Fatalf("%d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}
