package fieldnet_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/fieldnet"
)

type fakeRouter struct {
	mu                    sync.Mutex
	configurations        map[string]map[string]map[string]string
	calls                 []string
	applied               time.Time
	neverUp               bool
	missingPolls          int
	confirmed, rolledBack bool
}

// ServeHTTP serves the simulated device protocol.
func (router *fakeRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	router.mu.Lock()
	defer router.mu.Unlock()
	var request struct {
		Params []json.RawMessage `json:"params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&request)
	var token, object, method string
	var args map[string]json.RawMessage
	_ = json.Unmarshal(request.Params[0], &token)
	_ = json.Unmarshal(request.Params[1], &object)
	_ = json.Unmarshal(request.Params[2], &method)
	_ = json.Unmarshal(request.Params[3], &args)
	value := func(name string) string {
		var result string
		_ = json.Unmarshal(args[name], &result)
		return result
	}
	status := 0
	var data any = map[string]any{}
	router.calls = append(router.calls, object+"."+method)
	if object == "session" && method == "login" {
		if value("password") != "secret" {
			status = 6
		} else {
			data = map[string]string{
				"ubus_rpc_session": "fresh",
			}
		}
	} else if token != "fresh" {
		status = 6
	} else if object == "uci" {
		configuration, section := value("config"), value("section")
		switch method {
		case "delete":
			delete(router.configurations[configuration], section)
		case "add":
			var values map[string]string
			_ = json.Unmarshal(args["values"], &values)
			router.configurations[configuration][value("name")] = values
		case "apply":
			router.applied = time.Now()
		case "confirm":
			router.confirmed = true
		case "rollback":
			router.rolledBack = true
		default:
			status = 6
		}
	} else if strings.HasPrefix(object, "network.interface.vlan") && method == "status" {
		if router.missingPolls > 0 {
			router.missingPolls--
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []any{4}})
			return
		}
		section := strings.TrimPrefix(object, "network.interface.")
		data = map[string]any{
			"up": !router.neverUp && time.Since(router.applied) > time.Millisecond,
			"ipv4-address": []map[string]string{
				{
					"address": router.configurations["network"][section]["ipaddr"],
				},
			},
		}
	} else {
		status = 6
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"result": []any{
			status,
			data,
		},
	})
}

// TestRouter verifies the device behavior.
func TestRouter(t *testing.T) {
	for _, test := range []struct {
		name, password  string
		neverUp, cancel bool
		want            string
		missingPolls    int
	}{

		{
			name:     "configure",
			password: "secret",
		},
		{
			name:         "interface appears later",
			password:     "secret",
			missingPolls: 3,
		},
		{
			name:     "never up",
			password: "secret",
			neverUp:  true,
			want:     "R1",
		},
		{
			name:     "password",
			password: "bad",
			want:     "session.login",
		},
		{
			name:     "cancel",
			password: "secret",
			neverUp:  true,
			cancel:   true,
			want:     "context canceled",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := &fakeRouter{
				configurations: map[string]map[string]map[string]string{
					"network": {},
					"dhcp":    {},
				},
				neverUp:      test.neverUp,
				missingPolls: test.missingPolls,
			}
			server := httptest.NewServer(router)
			defer server.Close()
			manager := fieldnet.New(fieldnet.Config{
				Router: fieldnet.RouterConfig{
					Enabled:  true,
					Address:  server.URL,
					Username: "restricted",
					Password: test.password,
				},
				Timeout: time.Second,
			}, nil, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if test.cancel {
				timer := time.AfterFunc(40*time.Millisecond, cancel)
				defer timer.Stop()
			}
			err := manager.Configure(ctx, [6]int{
				254,
				0,
				1678,
				0,
				0,
				9999,
			})
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("got %v", err)
				}
				if test.neverUp && !router.rolledBack {
					t.Fatal("missing rollback")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !router.confirmed {
				t.Fatal("missing confirm")
			}
			if len(router.configurations["network"]) != 3 || len(router.configurations["dhcp"]) != 3 {
				t.Fatal("wrong sections")
			}
			if router.configurations["network"]["vlan10"]["ipaddr"] != "10.2.54.4" {
				t.Fatal("wrong address")
			}
			if err = manager.Configure(ctx, [6]int{}); err != nil {
				t.Fatal(err)
			}
			if len(router.configurations["network"]) != 0 {
				t.Fatal("empty stations retained")
			}
		})
	}
}

// TestOpenWrtIntegration verifies the device behavior.
func TestOpenWrtIntegration(t *testing.T) {
	address := os.Getenv("RALLYPILOT_OPENWRT_URL")
	user := os.Getenv("RALLYPILOT_OPENWRT_USER")
	password := os.Getenv("RALLYPILOT_OPENWRT_PASSWORD")
	if address == "" || user == "" || password == "" {
		t.Skip("real OpenWrt credentials are not set")
	}
	manager := fieldnet.New(fieldnet.Config{
		Router: fieldnet.RouterConfig{
			Enabled:        true,
			Address:        address,
			Username:       user,
			Password:       password,
			DeviceTemplate: "br-lan.%d",
		},
	}, nil, nil)
	defer func() {
		if err := manager.Configure(context.Background(), [6]int{}); err != nil {
			t.Error(err)
		}
	}()
	if err := manager.Configure(context.Background(), [6]int{
		254,
		0,
		1678,
		0,
		0,
		9999,
	}); err != nil {
		t.Fatal(err)
	}
}
