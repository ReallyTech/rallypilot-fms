package fieldnet

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// TestRunSkipsBusyRouter verifies monitoring preserves configuration state.
func TestRunSkipsBusyRouter(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":[0,{"ubus_rpc_session":"fresh"}]}`))
	}))
	defer server.Close()
	manager := New(Config{Router: RouterConfig{Enabled: true, Address: server.URL}}, nil, nil)
	// Model Configure holding the gate throughout its device operations.
	manager.gate <- struct{}{}
	_, revision := manager.snapshot()
	manager.record("router", revision, StateConfiguring, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	manager.Run(ctx)
	if requests.Load() != 0 {
		t.Fatal("router was checked while configuration held the gate")
	}
	if state := manager.Status().Router.State; state != StateConfiguring {
		t.Fatalf("router state = %s, want configuring", state)
	}
	<-manager.gate
	// A subsequent check must acquire and release the gate normally.
	ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	manager.Run(ctx)
	if requests.Load() != 2 || manager.Status().Router.State != StateOK {
		t.Fatal("router check did not resume after the gate was released")
	}
	select {
	case manager.gate <- struct{}{}:
		<-manager.gate
	default:
		t.Fatal("router check did not release the gate")
	}
}
