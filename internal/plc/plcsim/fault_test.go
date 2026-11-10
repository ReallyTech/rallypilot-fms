package plcsim

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestNetworkFaults(t *testing.T) {
	for _, test := range []struct {
		name    string
		hang    bool
		latency time.Duration
	}{{"hung", true, 0}, {"delayed", false, 30 * time.Millisecond}, {"normal", false, 0}} {
		t.Run(test.name, func(t *testing.T) {
			server, err := Listen("127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer server.Close()
			server.SetUnresponsive(test.hang)
			server.SetLatency(test.latency)
			server.SetRegister(0, 4)
			server.AddToRegister(0, 3)
			connection, err := net.Dial("tcp", server.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			_ = connection.SetDeadline(time.Now().Add(time.Second))
			request := []byte{0, 1, 0, 0, 0, 6, 1, 3, 0, 0, 0, 1}
			started := time.Now()
			if _, err := connection.Write(request); err != nil {
				t.Fatal(err)
			}
			if test.hang {
				_ = connection.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
				buffer := make([]byte, 1)
				if _, err := connection.Read(buffer); err == nil {
					t.Fatal("hung PLC answered")
				}
				return
			}
			response := make([]byte, 11)
			if _, err := io.ReadFull(connection, response); err != nil {
				t.Fatal(err)
			}
			if binary.BigEndian.Uint16(response[9:]) != 7 {
				t.Fatal(response)
			}
			if time.Since(started) < test.latency {
				t.Fatal("response arrived before latency")
			}
		})
	}
}
