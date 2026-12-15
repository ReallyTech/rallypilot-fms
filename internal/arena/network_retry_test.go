package arena

import (
	"log/slog"
	"testing"
	"time"
)

// TestFailedNetworkIsRetried checks that a failed field network is programmed
// again on its own once the retry delay has passed, and only before the match.
func TestFailedNetworkIsRetried(t *testing.T) {
	a := New(slog.New(slog.DiscardHandler), &recordingDS{}, NoNetwork{}, fastTimeline)
	a.m.state = StatePreStart
	a.m.network = NetworkFailed
	a.m.networkError = "access point unreachable"
	start := time.Unix(1000, 0)
	a.retryNetwork(start)
	a.retryNetwork(start.Add(networkRetryDelay - time.Second))
	if a.m.network != NetworkFailed {
		t.Fatalf("retried too early: %s", a.m.network)
	}
	a.retryNetwork(start.Add(networkRetryDelay))
	if a.m.network != NetworkConfiguring || a.m.networkError != "" {
		t.Fatalf("network = %s, error = %q", a.m.network, a.m.networkError)
	}

	a.m.network = NetworkFailed
	a.m.state = StateRunning
	a.retryNetwork(start)
	a.retryNetwork(start.Add(time.Hour))
	if a.m.network != NetworkFailed {
		t.Fatal("retried during a match")
	}
}
