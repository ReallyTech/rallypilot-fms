package ds

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// A host without the field address still runs the service, on every interface,
// and warns until the address appears.
func TestMissingFieldAddressWarnsInsteadOfBlocking(t *testing.T) {
	var present atomic.Bool
	server := NewServer(Config{BindIP: "10.0.100.5"})
	server.hasAddress = func(string) (bool, error) { return present.Load(), nil }
	server.addressCheckPeriod = 10 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		server.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()

	waitUntil(t, "service ready with a warning", func() bool {
		status := server.Status()
		return status.Ready && status.Warning != ""
	})
	tcp, _ := server.Addresses()
	if !tcp.(*net.TCPAddr).IP.IsUnspecified() {
		t.Errorf("bound %v, want every interface", tcp)
	}

	present.Store(true)
	waitUntil(t, "warning cleared", func() bool {
		status := server.Status()
		return status.Ready && status.Warning == ""
	})
}

func TestHostHasAddress(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "127.0.0.2"} {
		if present, err := hostHasAddress(ip); err != nil || !present {
			t.Errorf("%s: %v %v", ip, present, err)
		}
	}
	// TEST-NET-1 is reserved for documentation and never assigned to a host.
	if present, err := hostHasAddress("192.0.2.123"); err != nil || present {
		t.Errorf("documentation address: %v %v", present, err)
	}
	if _, err := hostHasAddress("not-an-address"); err == nil {
		t.Error("invalid address accepted")
	}
}

func waitUntil(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
