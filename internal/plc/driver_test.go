package plc_test

import (
	"github.com/penguin04172/rallypilot-fms/internal/field"

	"context"
	"github.com/penguin04172/rallypilot-fms/internal/plc"
	"github.com/penguin04172/rallypilot-fms/internal/plc/plcsim"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func eventually(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition did not become true")
}
func TestDriver(t *testing.T) {
	server, err := plcsim.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.SetFieldEStop(true)
	server.SetEStop(field.R1, true)
	server.SetAStop(field.B2, true)
	server.SetRegister(10, 42)
	driver := plc.New(plc.Config{Enabled: true, Address: server.Addr().String(), Period: 10 * time.Millisecond, Timeout: 20 * time.Millisecond, SeasonCoils: []plc.NamedPoint{{Name: "motor", Address: 16}}, SeasonRegisters: []plc.NamedPoint{{Name: "count", Address: 10}}}, nil)
	driver.SetOutputs(field.PLCOutputs{Season: map[string]bool{"motor": true}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { driver.Run(ctx); close(done) }()
	defer cancel()
	eventually(t, func() bool { return driver.Inputs().Healthy })
	inputs := driver.Inputs()
	if !inputs.FieldEStop || !inputs.Stations[0].EStopPressed || !inputs.Stations[4].AStopPressed || inputs.Counters["count"] != 42 {
		t.Fatalf("inputs: %+v", inputs)
	}
	if !server.Coils()[16] {
		t.Fatal("season coil missing")
	}
	heartbeat := server.Coils()[0]
	eventually(t, func() bool { return server.Coils()[0] != heartbeat })
	driver.SetOutputs(field.PLCOutputs{MatchReset: true})
	eventually(t, func() bool { return server.Coils()[1] })
	eventually(t, func() bool { return !server.Coils()[1] })
	server.SetBoxHealthy(field.R3, false)
	eventually(t, func() bool { return !driver.Inputs().Stations[2].Healthy })
	server.SetHang(true)
	eventually(t, func() bool { return !driver.Inputs().Healthy })
	server.SetHang(false)
	eventually(t, func() bool { return driver.Inputs().Healthy })
	server.SetException(2)
	eventually(t, func() bool { return strings.Contains(driver.Status().Error, "illegal data address") })
	server.SetException(0)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancel blocked")
	}
}
func TestValidation(t *testing.T) {
	tests := []plc.Config{{UnitID: 248}, {Period: -1}, {Timeout: -1}, {Enabled: true}, {SeasonCoils: []plc.NamedPoint{{Name: "x", Address: 7}}}, {SeasonRegisters: []plc.NamedPoint{{Name: "x", Address: 2000}}}, {SeasonRegisters: []plc.NamedPoint{{Name: "x", Address: 0}, {Name: "x", Address: 1}}}}
	for index, config := range tests {
		if err := plc.New(plc.Config{}, nil).Apply(config); err == nil {
			t.Errorf("case %d accepted", index)
		}
	}
}
func TestFrames(t *testing.T) {
	for _, test := range []struct {
		name      string
		response  []byte
		wantError bool
	}{
		{"valid", []byte{0, 1, 0, 0, 0, 4, 1, 2, 1, 1}, false},
		{"transaction", []byte{0, 2, 0, 0, 0, 4, 1, 2, 1, 1}, true},
		{"short", []byte{0, 1, 0}, true},
		{"exception", []byte{0, 1, 0, 0, 0, 3, 1, 130, 2}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			clientConnection, serverConnection := net.Pipe()
			defer serverConnection.Close()
			client := plc.NewClient(clientConnection, 1, time.Second)
			defer client.Close()
			result := make(chan []byte, 1)
			go func() {
				request := make([]byte, 12)
				_, err := io.ReadFull(serverConnection, request)
				if err != nil {
					result <- nil
					return
				}
				result <- request
				serverConnection.Write(test.response)
				serverConnection.Close()
			}()
			values, err := client.ReadDiscreteInputs(0, 1)
			if (err != nil) != test.wantError {
				t.Fatalf("values %v error %v", values, err)
			}
			request := <-result
			expected := []byte{0, 1, 0, 0, 0, 6, 1, 2, 0, 0, 0, 1}
			if string(request) != string(expected) {
				t.Fatalf("request %v", request)
			}
		})
	}
}
