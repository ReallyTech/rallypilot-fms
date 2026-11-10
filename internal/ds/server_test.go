package ds

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

func TestCheckAddress(t *testing.T) {
	var frame field.Frame
	frame.Stations[field.R1].Team = 254
	frame.Stations[field.B2].Team = 1678

	cases := []struct {
		name         string
		checking     bool
		ip           string
		team         int
		wantStatus   byte
		wantActually string
	}{
		{"team in its own subnet", true, "10.2.54.100", 254, statusOK, ""},
		{"plugged into another match team's station", true, "10.16.78.100", 254, statusWrongStation, "B2"},
		{"plugged into a station not in this match", true, "10.99.99.100", 254, statusWrongStation, "?"},
		{"non-team address is not judged", true, "127.0.0.1", 254, statusOK, ""},
		{"flat network skips the check", false, "10.16.78.100", 254, statusOK, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := NewServer(Config{CheckStation: c.checking})
			server.Update(frame, false)
			status, actually := server.checkAddress(net.ParseIP(c.ip), c.team)
			if status != c.wantStatus || actually != c.wantActually {
				t.Errorf("got status %d in %q", status, actually)
			}
		})
	}
}

func TestStatusIgnoredFromOtherMachines(t *testing.T) {
	var frame field.Frame
	frame.Stations[field.R1].Team = 254
	server := NewServer(Config{})
	server.Update(frame, false)

	address := net.ParseIP("10.2.54.100")
	ip := mustAddr(t, address)
	server.stations[field.R1] = &connection{team: 254, station: field.R1, ip: ip}

	report := statusReport{team: 254, robot: true, batteryVolts: 12}
	server.applyStatus(report, mustAddr(t, net.ParseIP("10.9.99.5")))
	if server.Links()[field.R1].Robot {
		t.Fatal("a status packet from another machine marked the robot connected")
	}
	server.applyStatus(report, ip)
	if !server.Links()[field.R1].Robot {
		t.Fatal("the connected machine's status was ignored")
	}
}

func TestLinkExpires(t *testing.T) {
	var frame field.Frame
	frame.Stations[field.R1].Team = 254
	server := NewServer(Config{})
	server.Update(frame, false)
	ip := mustAddr(t, net.ParseIP("10.2.54.100"))
	// lastSeen stays zero, as it is before any status packet arrives.
	server.stations[field.R1] = &connection{
		team: 254, station: field.R1, ip: ip,
		link: field.Link{DS: true, Robot: true, BatteryVolts: 12, WrongStation: "B1"},
	}
	link := server.Links()[field.R1]
	if link.DS || link.Robot || link.BatteryVolts != 0 {
		t.Errorf("stale link reported as live: %+v", link)
	}
	if link.WrongStation != "B1" {
		t.Errorf("wrong-station warning must survive a stale link: %+v", link)
	}
}

func mustAddr(t *testing.T, ip net.IP) netip.Addr {
	t.Helper()
	addr, ok := netip.AddrFromSlice(ip.To4())
	if !ok {
		t.Fatalf("bad address %v", ip)
	}
	return addr
}

// addressedConnection lets the in-process pipe participate in station assignment.
type addressedConnection struct{ net.Conn }

// RemoteAddr supplies the TCP address required by registration.
func (conn addressedConnection) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 12345}
}

func TestLogConnectionLifecycle(t *testing.T) {
	server := NewServer(Config{})
	var frame field.Frame
	frame.Stations[field.R1].Team = 254
	server.Update(frame, false)
	connect := func() (net.Conn, <-chan struct{}) {
		t.Helper()
		client, peer := net.Pipe()
		done := make(chan struct{})
		go func() { server.handleConnection(addressedConnection{peer}); close(done) }()
		t.Cleanup(func() { client.Close(); <-done })
		client.SetDeadline(time.Now().Add(time.Second))
		if _, err := client.Write([]byte{0, 3, typeLegacyHello, 0, 254}); err != nil {
			t.Fatal(err)
		}
		if _, err := readTagged(client, make([]byte, maxTCPPacket)); err != nil {
			t.Fatal(err)
		}
		return client, done
	}
	waitReport := func(want field.DSReported) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for server.Links()[field.R1].DSReported != want {
			if time.Now().After(deadline) {
				t.Fatalf("links: %+v", server.Links())
			}
			time.Sleep(time.Millisecond)
		}
	}
	client, _ := connect()
	packet := []byte{0, 7, typeLog, 0, 0, 0, 0, 0, logAuto}
	if _, err := client.Write(packet); err != nil {
		t.Fatal(err)
	}
	report := field.DSReported{Valid: true, Auto: true, Enabled: true}
	waitReport(report)
	replacement, done := connect()
	// The assignment write completes before register installs the replacement.
	server.mu.Lock()
	server.mu.Unlock()
	waitReport(report)
	if _, err := replacement.Write([]byte{0, 1, typeKeepalive}); err != nil {
		t.Fatal(err)
	}
	waitReport(report)
	replacement.Close()
	<-done
	waitReport(field.DSReported{})
	fresh, _ := connect()
	if _, err := fresh.Write([]byte{0, 1, typeKeepalive}); err != nil {
		t.Fatal(err)
	}
	waitReport(field.DSReported{})
}
