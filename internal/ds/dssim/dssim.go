// Package dssim simulates a Driver Station and its robot, for tests and for
// exercising the field without hardware.
package dssim

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand"
	"net"
	"strconv"
	"sync"
	"time"
)

const statusPeriod = 50 * time.Millisecond

// Control is one decoded control packet.
type Control struct {
	Auto             bool `json:"auto"`
	Enabled          bool `json:"enabled"`
	EStop            bool `json:"eStop"`
	AStop            bool `json:"aStop"`
	Station          int  `json:"station"`
	MatchType        int  `json:"matchType"`
	MatchNumber      int  `json:"matchNumber"`
	SecondsRemaining int  `json:"secondsRemaining"`
}

// Config configures a simulated Driver Station.
type Config struct {
	Team       int
	TCPAddr    string // Field TCP address, such as 10.0.100.5:1750.
	StatusAddr string // Field UDP status address, such as 10.0.100.5:1160.
	// Legacy uses the older handshake and listens on port 1121. Only one legacy
	// simulator can run per machine.
	Legacy bool
}

// Sim is a running simulated Driver Station.
type Sim struct {
	cfg            Config
	disconnected   bool
	connected      bool
	connection     net.Conn
	packetLoss     float64
	latency        time.Duration
	batteryVolts   float64
	reportedMode   string
	packetsSent    uint64
	packetsDropped uint64
	// packetsLost counts only the packets the loss setting dropped, which the status packet reports.
	packetsLost uint64
	random      *rand.Rand

	mu            sync.Mutex
	robotLinked   bool
	assignStatus  int
	assignStation int
	assigned      bool
	last          Control
	received      bool
	history       []Control
	onChange      func(Control)
}

// New returns a Sim whose robot starts linked.
func New(cfg Config) *Sim {
	return &Sim{cfg: cfg, robotLinked: true, assignStatus: -1, batteryVolts: 12.5, reportedMode: "actual", random: rand.New(rand.NewSource(int64(cfg.Team)))}
}

// OnChange registers fn to run whenever the commanded state changes.
func (s *Sim) OnChange(fn func(Control)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onChange = fn
}

// SetRobotLinked simulates the robot connecting or disconnecting.
func (s *Sim) SetRobotLinked(linked bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.robotLinked = linked
}

// Assignment returns the last status code and station from the field.
func (s *Sim) Assignment() (status, station int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.assignStatus, s.assignStation, s.assigned
}

// Last returns the most recent control packet.
func (s *Sim) Last() (Control, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.received
}

// History returns each distinct enable and mode combination in order received.
func (s *Sim) History() []Control {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Control(nil), s.history...)
}

// Run stays connected until ctx ends, reconnecting whenever the field drops it.
func (s *Sim) Run(ctx context.Context) {
	for ctx.Err() == nil {
		s.mu.Lock()
		disconnected := s.disconnected
		s.mu.Unlock()
		if !disconnected {
			_ = s.session(ctx)
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (s *Sim) session(ctx context.Context) error {
	port := 0
	if s.cfg.Legacy {
		port = 1121
	}
	control, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		return err
	}
	defer control.Close()

	var dialer net.Dialer
	tcp, err := dialer.DialContext(ctx, "tcp4", s.cfg.TCPAddr)
	if err != nil {
		return err
	}
	defer tcp.Close()
	s.mu.Lock()
	if s.disconnected {
		s.mu.Unlock()
		return fmt.Errorf("disconnected")
	}
	s.connection = tcp
	s.connected = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.connected = false
		s.connection = nil
		s.mu.Unlock()
	}()
	sessionDone := make(chan struct{})
	defer close(sessionDone)
	go func() {
		select {
		case <-ctx.Done():
			tcp.Close()
		case <-sessionDone:
		}
	}()

	controlPort := control.LocalAddr().(*net.UDPAddr).Port
	if _, err := tcp.Write(s.helloPacket(controlPort)); err != nil {
		return err
	}
	if err := s.readAssignment(tcp); err != nil {
		return err
	}

	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer control.Close()
	defer tcp.Close()
	defer cancel()

	wg.Go(func() { s.readControl(control) })
	wg.Go(func() { s.sendStatus(sessionCtx) })
	wg.Go(func() { s.keepalive(sessionCtx, tcp) })

	// The field closes this socket to force a new assignment.
	buffer := make([]byte, 1500)
	for {
		if _, err := s.readTagged(tcp, buffer); err != nil {
			return err
		}
	}
}

func (s *Sim) helloPacket(controlPort int) []byte {
	if s.cfg.Legacy {
		return []byte{0, 3, 24, byte(s.cfg.Team >> 8), byte(s.cfg.Team)}
	}
	team := strconv.Itoa(s.cfg.Team)
	packet := []byte{0, byte(5 + len(team)), 30, byte(controlPort >> 8), byte(controlPort), 0, byte(len(team))}
	return append(packet, team...)
}

func (s *Sim) readTagged(tcp net.Conn, buffer []byte) ([]byte, error) {
	if _, err := io.ReadFull(tcp, buffer[:2]); err != nil {
		return nil, err
	}
	length := int(binary.BigEndian.Uint16(buffer))
	if 2+length > len(buffer) {
		return nil, fmt.Errorf("packet too long: %d", length)
	}
	if _, err := io.ReadFull(tcp, buffer[2:2+length]); err != nil {
		return nil, err
	}
	return buffer[:2+length], nil
}

func (s *Sim) readAssignment(tcp net.Conn) error {
	buffer := make([]byte, 1500)
	packet, err := s.readTagged(tcp, buffer)
	if err != nil {
		return err
	}
	if len(packet) < 5 || (packet[2] != 31 && packet[2] != 25) {
		return fmt.Errorf("unexpected assignment packet: %v", packet)
	}
	s.mu.Lock()
	s.assignStation = int(packet[3])
	s.assignStatus = int(packet[4])
	s.assigned = true
	s.mu.Unlock()
	return nil
}

func (s *Sim) readControl(control *net.UDPConn) {
	buffer := make([]byte, 1500)
	for {
		count, _, err := control.ReadFromUDP(buffer)
		if err != nil {
			return
		}
		if count < 22 {
			continue
		}
		s.record(Control{
			Auto:             buffer[3]&0x02 != 0,
			Enabled:          buffer[3]&0x04 != 0,
			AStop:            buffer[3]&0x40 != 0,
			EStop:            buffer[3]&0x80 != 0,
			Station:          int(buffer[5]),
			MatchType:        int(buffer[6]),
			MatchNumber:      int(binary.BigEndian.Uint16(buffer[7:])),
			SecondsRemaining: int(binary.BigEndian.Uint16(buffer[20:])),
		})
	}
}

func (s *Sim) record(control Control) {
	s.mu.Lock()
	changed := !s.received || s.last.Auto != control.Auto || s.last.Enabled != control.Enabled ||
		s.last.EStop != control.EStop || s.last.AStop != control.AStop
	s.last = control
	s.received = true
	var notify func(Control)
	if changed {
		s.history = append(s.history, control)
		notify = s.onChange
	}
	s.mu.Unlock()
	if notify != nil {
		notify(control)
	}
}

func (s *Sim) sendStatus(ctx context.Context) {
	address, err := net.ResolveUDPAddr("udp4", s.cfg.StatusAddr)
	if err != nil {
		return
	}
	conn, err := net.DialUDP("udp4", nil, address)
	if err != nil {
		return
	}
	defer conn.Close()
	ticker := time.NewTicker(statusPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			drop := s.disconnected || s.random.Float64() < s.packetLoss
			latency := s.latency
			if drop {
				s.packetsDropped++
				if !s.disconnected {
					s.packetsLost++
				}
			}
			s.mu.Unlock()
			if drop {
				continue
			}
			timer := time.NewTimer(latency)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			s.mu.Lock()
			if s.disconnected {
				s.mu.Unlock()
				continue
			}
			s.mu.Unlock()
			if _, err := conn.Write(s.statusPacket()); err == nil {
				s.mu.Lock()
				s.packetsSent++
				s.mu.Unlock()
			}
		}
	}
}

func (s *Sim) statusPacket() []byte {
	s.mu.Lock()
	linked := s.robotLinked
	volts := s.batteryVolts
	missed := min(s.packetsLost, 0xffff)
	tripMs := min(5+2*s.latency.Milliseconds(), 255)
	s.mu.Unlock()
	flags := byte(0x10) // Radio.
	battery := []byte{0, 0}
	if linked {
		flags |= 0x08 | 0x20 // roboRIO and robot code.
		battery = []byte{byte(volts), byte((volts - float64(int(volts))) * 256)}
	}
	return []byte{
		0, 0, 0, flags, byte(s.cfg.Team >> 8), byte(s.cfg.Team), battery[0], battery[1],
		// Health tag: the packets lost so far and the round trip, as a real Driver Station reports them.
		6, 1, byte(missed >> 8), byte(missed), 0, 0, byte(tripMs),
	}
}

func (s *Sim) keepalive(ctx context.Context, tcp net.Conn) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := tcp.Write(append([]byte{0, 1, 29}, s.logPacket()...)); err != nil {
				return
			}
		}
	}
}
