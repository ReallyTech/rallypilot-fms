package vh113sim

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

func TestUnresponsiveRelease(t *testing.T) {
	simulator := New(Options{})
	simulator.SetUnresponsive(true)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		simulator.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/status", nil).WithContext(ctx))
	}()
	simulator.SetUnresponsive(false)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("request remained blocked")
	}
}
