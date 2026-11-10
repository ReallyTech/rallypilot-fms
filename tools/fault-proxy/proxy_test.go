package main

import (
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTCPForwarding(t *testing.T) {
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	go func() {
		connection, err := upstream.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		_, _ = io.Copy(connection, connection)
	}()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	device := newProxy()
	go device.serveTCP(listener, upstream.Addr().String())
	client, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(time.Second))
	if _, err := client.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 5)
	if _, err := io.ReadFull(client, reply); err != nil {
		t.Fatal(err)
	}
	if string(reply) != "hello" {
		t.Fatal(string(reply))
	}
}

func TestUDPForwarding(t *testing.T) {
	upstream, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	go func() {
		buffer := make([]byte, 128)
		for {
			count, address, err := upstream.ReadFrom(buffer)
			if err != nil {
				return
			}
			_, _ = upstream.WriteTo(buffer[:count], address)
		}
	}()
	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	device := newProxy()
	go device.serveUDP(listener, upstream.LocalAddr().String())
	client, err := net.Dial("udp", listener.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(time.Second))
	_, _ = client.Write([]byte("hello"))
	reply := make([]byte, 128)
	count, err := client.Read(reply)
	if err != nil {
		t.Fatal(err)
	}
	if string(reply[:count]) != "hello" {
		t.Fatal(string(reply[:count]))
	}
}

func TestTCPRefuseAndReset(t *testing.T) {
	for _, mode := range []string{"refuse", "reset"} {
		t.Run(mode, func(t *testing.T) {
			upstream, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer upstream.Close()
			go func() {
				connection, err := upstream.Accept()
				if err != nil {
					return
				}
				defer connection.Close()
				_, _ = io.Copy(connection, connection)
			}()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			device := newProxy()
			if mode == "refuse" {
				device.mode = "refuse"
			}
			go device.serveTCP(listener, upstream.Addr().String())
			client, err := net.Dial("tcp", listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_ = client.SetDeadline(time.Now().Add(time.Second))
			buffer := make([]byte, 1)
			if mode == "reset" {
				_, _ = client.Write([]byte("x"))
				if _, err := io.ReadFull(client, buffer); err != nil {
					t.Fatal(err)
				}
				response := httptest.NewRecorder()
				device.handler().ServeHTTP(response, httptest.NewRequest("POST", "/fault", strings.NewReader(`{"mode":"reset"}`)))
				if response.Code != 200 {
					t.Fatal(response.Body.String())
				}
			}
			if _, err := client.Read(buffer); err == nil {
				t.Fatal("connection remained open")
			}
		})
	}
}

func TestUDPDropFaults(t *testing.T) {
	for _, test := range []struct {
		mode string
		loss float64
	}{{"blackhole", 0}, {"refuse", 0}, {"pass", 100}} {
		t.Run(test.mode, func(t *testing.T) {
			upstream, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer upstream.Close()
			listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			device := newProxy()
			device.mode = test.mode
			device.loss = test.loss
			go device.serveUDP(listener, upstream.LocalAddr().String())
			client, err := net.Dial("udp", listener.LocalAddr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_, _ = client.Write([]byte("drop"))
			_ = upstream.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
			buffer := make([]byte, 128)
			if _, _, err := upstream.ReadFrom(buffer); err == nil {
				t.Fatal("dropped datagram reached target")
			}
		})
	}
}
