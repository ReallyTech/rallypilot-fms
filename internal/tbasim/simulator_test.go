package tbasim

import (
	"bytes"
	"image/png"
	"net/http/httptest"
	"testing"
)

func TestSampleAndFailure(t *testing.T) {
	if _, err := png.Decode(bytes.NewReader(SamplePNG())); err != nil {
		t.Fatal(err)
	}
	simulator := New(Options{EventCode: "2026test"})
	simulator.SetFailure(500)
	for index, want := range []int{500, 200} {
		response := httptest.NewRecorder()
		simulator.ServeHTTP(response, httptest.NewRequest("GET", "/api/v3/event/2026test", nil))
		if response.Code != want {
			t.Fatalf("request %d: %d", index, response.Code)
		}
	}
}
