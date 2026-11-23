package fieldnet_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/fieldnet"
	"github.com/penguin04172/rallypilot-fms/internal/fieldnet/vh113sim"
)

// TestAccessPoint verifies the device behavior.
func TestAccessPoint(t *testing.T) {
	for _, test := range []struct {
		name    string
		options vh113sim.Options
		timeout time.Duration
		want    string
	}{

		{
			name: "accepted",
			options: vh113sim.Options{
				Delay:    time.Millisecond,
				Password: "secret",
			},
			timeout: time.Second,
		},

		{
			name: "wrong station",
			options: vh113sim.Options{
				WrongSSID: "1234",
			},
			timeout: 40 * time.Millisecond,
			want:    "R2 has SSID 1234, expected 254",
		},

		{
			name: "timeout",
			options: vh113sim.Options{
				Delay: time.Hour,
			},
			timeout: 40 * time.Millisecond,
			want:    "CONFIGURING",
		},

		{
			name: "device fault",
			options: vh113sim.Options{
				ForceError: true,
			},
			timeout: 40 * time.Millisecond,
			want:    "ERROR",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			simulator := vh113sim.New(test.options)
			server := httptest.NewServer(simulator)
			defer server.Close()
			manager := fieldnet.New(fieldnet.Config{
				AccessPoint: fieldnet.AccessPointConfig{
					Enabled:  true,
					Address:  server.URL,
					Password: "secret",
					Channel:  37,
				},
				Timeout: test.timeout,
			}, func(context.Context, int) (string, error) {
				return "private-key", nil
			}, nil)
			err := manager.Configure(context.Background(), [6]int{
				0,
				254,
			})
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %s", err, test.want)
			}
		})
	}
}

// TestRebootResend verifies the device behavior.
func TestRebootResend(t *testing.T) {
	simulator := vh113sim.New(vh113sim.Options{})
	server := httptest.NewServer(simulator)
	defer server.Close()
	manager := fieldnet.New(fieldnet.Config{
		AccessPoint: fieldnet.AccessPointConfig{
			Enabled: true,
			Address: server.URL,
		},
	}, func(context.Context, int) (string, error) {
		return "key", nil
	}, nil)
	if err := manager.Configure(context.Background(), [6]int{
		254,
	}); err != nil {
		t.Fatal(err)
	}
	simulator.Reboot(fieldnet.APConfiguration{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		manager.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, count := simulator.Counts()
		if count == 2 {
			return
		}
		select {
		case <-deadline.C:
			t.Fatal("configuration was not resent")
		case <-ticker.C:
		}
	}
}
