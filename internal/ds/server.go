package ds

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/diag"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

const (
	defaultSendPeriod = 500 * time.Millisecond
	bindRetryPeriod   = 5 * time.Second
	tcpWriteTimeout   = 100 * time.Millisecond
)

// Config configures a Server.
type Config struct {
	// BindIP is the local address for all sockets. Empty means every interface.
	BindIP     string
	TCPPort    int
	StatusPort int
	// SendPeriod is the control packet interval. State changes send sooner.
	SendPeriod time.Duration
	// CheckStation compares a Driver Station's 10.TE.AM.x address with its team.
	// It only works when each station has its own team subnet.
	CheckStation bool
	EventName    string
	Log          *slog.Logger
}

type connection struct {
	team        int
	station     field.Station
	tcp         net.Conn
	ip          netip.Addr
	control     netip.AddrPort
	packetCount uint16
	legacy      bool
	sentData    string

	link     field.Link
	lastSeen time.Time
}

// Server accepts Driver Stations and exchanges packets with them.
type Server struct {
	cfg  Config
	wake chan struct{}
	// sendIntervals shows whether control packets leave on time.
	sendIntervals *diag.Intervals

	mu       sync.Mutex
	frame    field.Frame
	stations [field.NumStations]*connection
	rejected map[net.Conn]struct{}
	status   field.ServiceStatus
	// lite asks Driver Stations that join from now on to keep their own stop key.
	lite    bool
	udp     *net.UDPConn
	tcpAddr net.Addr
	udpAddr net.Addr
	// hasAddress reports whether this host has an IP address, checked every
	// addressCheckPeriod; tests replace both.
	hasAddress         func(ip string) (bool, error)
	addressCheckPeriod time.Duration
}

// NewServer returns a Server. Call Run to start it.
func NewServer(cfg Config) *Server {
	if cfg.SendPeriod <= 0 {
		cfg.SendPeriod = defaultSendPeriod
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &Server{
		cfg:      cfg,
		wake:     make(chan struct{}, 1),
		rejected: map[net.Conn]struct{}{},
		// A gap half a period longer than planned is worth counting.
		sendIntervals:      diag.NewIntervals(cfg.SendPeriod * 3 / 2),
		status:             field.ServiceStatus{Error: messages.New("ds.not_started").String()},
		hasAddress:         hostHasAddress,
		addressCheckPeriod: bindRetryPeriod,
	}
}

// Run serves until ctx ends. When this host lacks the field address, the
// service listens on every interface and warns instead of refusing to run, so
// setup and practice work away from the field; Driver Stations reach it as soon
// as the field adapter gets the address. Other bind failures are retried.
func (s *Server) Run(ctx context.Context) {
	for {
		bindIP := s.cfg.BindIP
		if bindIP != "" && s.fieldAddressWarning() != "" {
			bindIP = ""
		}
		tcp, udp, err := s.bind(bindIP)
		if err == nil {
			s.serve(ctx, tcp, udp)
			return
		}
		s.mu.Lock()
		changed := s.status.Error != err.Error()
		s.status = field.ServiceStatus{Error: err.Error()}
		s.mu.Unlock()
		if changed {
			s.cfg.Log.Error("driver station service cannot bind; retrying", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(bindRetryPeriod):
		}
	}
}

// fieldAddressWarning explains why the host's field address is missing, or
// returns "" when it is present or no address was asked for.
func (s *Server) fieldAddressWarning() string {
	if s.cfg.BindIP == "" {
		return ""
	}
	present, err := s.hasAddress(s.cfg.BindIP)
	if err != nil {
		return messages.New("ds.address_check_failed", "error", err).String()
	}
	if !present {
		return messages.New("ds.address_missing", "address", s.cfg.BindIP).String()
	}
	return ""
}

// watchFieldAddress keeps the warning current while the service runs, so it
// clears once the field adapter gets its address.
func (s *Server) watchFieldAddress(ctx context.Context) {
	if s.cfg.BindIP == "" {
		return
	}
	ticker := time.NewTicker(s.addressCheckPeriod)
	defer ticker.Stop()
	for {
		warning := s.fieldAddressWarning()
		s.mu.Lock()
		changed := s.status.Ready && s.status.Warning != warning
		if changed {
			s.status.Warning = warning
		}
		s.mu.Unlock()
		if changed && warning != "" {
			s.cfg.Log.Warn("field address missing", "address", s.cfg.BindIP)
		} else if changed {
			s.cfg.Log.Info("field address present", "address", s.cfg.BindIP)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// hostHasAddress reports whether one of this host's interfaces has ip.
func hostHasAddress(ip string) (bool, error) {
	want := net.ParseIP(ip)
	if want == nil {
		return false, messages.Wrap(nil, "ds.bad_address", "address", ip)
	}
	// Every 127.x.x.x address answers locally, though only 127.0.0.1 is listed.
	if want.IsLoopback() {
		return true, nil
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return false, err
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.Equal(want) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Server) bind(bindIP string) (net.Listener, *net.UDPConn, error) {
	tcp, err := net.Listen("tcp4", net.JoinHostPort(bindIP, fmt.Sprint(s.cfg.TCPPort)))
	if err != nil {
		return nil, nil, messages.WrapCause(nil, err, "ds.tcp_failed", "port", s.cfg.TCPPort)
	}
	address, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(bindIP, fmt.Sprint(s.cfg.StatusPort)))
	if err != nil {
		tcp.Close()
		return nil, nil, err
	}
	udp, err := net.ListenUDP("udp4", address)
	if err != nil {
		tcp.Close()
		return nil, nil, messages.WrapCause(nil, err, "ds.udp_failed", "port", s.cfg.StatusPort)
	}
	return tcp, udp, nil
}

func (s *Server) serve(ctx context.Context, tcp net.Listener, udp *net.UDPConn) {
	s.mu.Lock()
	s.udp = udp
	s.tcpAddr = tcp.Addr()
	s.udpAddr = udp.LocalAddr()
	s.status = field.ServiceStatus{Ready: true}
	s.mu.Unlock()
	s.cfg.Log.Info("driver station service listening", "tcp", tcp.Addr(), "udp", udp.LocalAddr())

	var wg sync.WaitGroup
	wg.Go(func() { s.watchFieldAddress(ctx) })
	wg.Go(func() { s.acceptLoop(tcp, &wg) })
	wg.Go(func() { s.statusLoop(udp) })
	wg.Go(func() { s.sendLoop(ctx, udp) })

	<-ctx.Done()
	tcp.Close()
	udp.Close()
	s.mu.Lock()
	s.status = field.ServiceStatus{Error: messages.New("ds.stopped").String()}
	for i, conn := range s.stations {
		if conn != nil {
			conn.tcp.Close()
			s.stations[i] = nil
		}
	}
	for conn := range s.rejected {
		conn.Close()
	}
	s.mu.Unlock()
	wg.Wait()
}

// Addresses returns the bound sockets, or nil before they are bound.
func (s *Server) Addresses() (tcp, udp net.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tcpAddr, s.udpAddr
}

// Status reports whether the service holds its ports.
func (s *Server) Status() field.ServiceStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// SetLite turns Driver Station lite mode on or off for stations that connect from
// now on. Connected stations keep the mode they joined with until they reconnect.
func (s *Server) SetLite(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lite = on
}

// Update replaces what is sent to Driver Stations. It does no network writes,
// so it is safe on the control loop. Immediate asks for packets right away.
func (s *Server) Update(frame field.Frame, immediate bool) {
	s.mu.Lock()
	assignmentChanged := false
	for i := range frame.Stations {
		if frame.Stations[i].Team == s.frame.Stations[i].Team {
			continue
		}
		assignmentChanged = true
		if conn := s.stations[i]; conn != nil {
			// Closing makes the Driver Station reconnect and get its new assignment.
			conn.tcp.Close()
			s.stations[i] = nil
		}
	}
	if assignmentChanged {
		for conn := range s.rejected {
			conn.Close()
			delete(s.rejected, conn)
		}
	}
	s.frame = frame
	s.mu.Unlock()

	if immediate {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// Links returns each station's current connection health.
func (s *Server) Links() [field.NumStations]field.Link {
	s.mu.Lock()
	defer s.mu.Unlock()
	var links [field.NumStations]field.Link
	now := time.Now()
	for i, conn := range s.stations {
		if conn == nil {
			continue
		}
		links[i] = conn.link
		if now.Sub(conn.lastSeen) > udpLinkTimeout {
			links[i] = field.Link{WrongStation: conn.link.WrongStation, DSReported: conn.link.DSReported}
		}
	}
	return links
}

func (s *Server) acceptLoop(listener net.Listener, wg *sync.WaitGroup) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.cfg.Log.Warn("accept failed", "error", err)
			continue
		}
		wg.Go(func() { s.handleConnection(conn) })
	}
}

func (s *Server) handleConnection(tcp net.Conn) {
	defer tcp.Close()
	buffer := make([]byte, maxTCPPacket)
	packet, err := readTagged(tcp, buffer)
	if err != nil {
		s.cfg.Log.Debug("driver station handshake failed", "remote", tcp.RemoteAddr(), "error", err)
		return
	}
	greeting, err := decodeHello(packet)
	if err != nil {
		s.cfg.Log.Warn("invalid driver station hello", "remote", tcp.RemoteAddr(), "error", err)
		return
	}
	if !greeting.validTeam {
		s.reject(tcp, greeting, statusInvalidTeam, buffer)
		return
	}

	conn := s.register(tcp, greeting)
	if conn == nil {
		s.reject(tcp, greeting, statusNotInMatch, buffer)
		return
	}
	s.cfg.Log.Info("driver station connected", "team", conn.team, "station", conn.station, "remote", tcp.RemoteAddr())

	for {
		packet, err := readTagged(tcp, buffer)
		if err != nil {
			break
		}
		// Keepalives only reset the read deadline.
		switch packet[2] {
		case typeKeepalive:
		case typeLog:
			report, err := decodeLog(packet)
			if err != nil {
				s.cfg.Log.Debug("invalid driver station log", "team", conn.team, "error", err)
				continue
			}
			s.mu.Lock()
			conn.link.DSReported = report
			s.mu.Unlock()
		default:
			s.cfg.Log.Debug("unknown driver station packet", "team", conn.team, "type", packet[2])
		}
	}

	s.mu.Lock()
	if s.stations[conn.station] == conn {
		s.stations[conn.station] = nil
	}
	s.mu.Unlock()
	s.cfg.Log.Info("driver station disconnected", "team", conn.team, "station", conn.station)
}

// register assigns the Driver Station to its team's station, or returns nil
// when the team is not in the current match.
func (s *Server) register(tcp net.Conn, greeting hello) *connection {
	remote, ok := tcp.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return nil
	}
	ip, ok := netip.AddrFromSlice(remote.IP)
	if !ok {
		return nil
	}
	ip = ip.Unmap()

	s.mu.Lock()
	station, ok := s.stationOf(greeting.team)
	lite := s.lite
	s.mu.Unlock()
	if !ok {
		return nil
	}
	status, wrongStation := s.checkAddress(remote.IP, greeting.team)
	// Older Driver Stations cannot name their port; in lite mode they listen on another.
	controlPort := greeting.controlPort
	if greeting.legacy && lite {
		controlPort = LiteControlPort
	}

	reply := encodeAssign(greeting.legacy, station, status, greeting.team, lite)
	if name := encodeEventName(s.cfg.EventName); name != nil {
		reply = append(reply, name...)
	}
	// Written without the lock: a stuck client must not hold up the control loop.
	_ = tcp.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := tcp.Write(reply); err != nil {
		return nil
	}

	conn := &connection{
		team:    greeting.team,
		station: station,
		tcp:     tcp,
		ip:      ip,
		control: netip.AddrPortFrom(ip, uint16(controlPort)),
		legacy:  greeting.legacy,
		link:    field.Link{WrongStation: wrongStation},
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// The assignment may have changed during the write.
	if s.frame.Stations[station].Team != greeting.team {
		return nil
	}
	if previous := s.stations[station]; previous != nil {
		if previous.team == conn.team {
			conn.link.DSReported = previous.link.DSReported
		}
		previous.tcp.Close()
	}
	s.stations[station] = conn
	return conn
}

// checkAddress compares a Driver Station's address with its team. It returns
// the status to send and, when wrong, the station it is physically plugged into.
func (s *Server) checkAddress(ip net.IP, team int) (byte, string) {
	if !s.cfg.CheckStation {
		return statusOK, ""
	}
	ipTeam, isTeamAddress := teamFromAddress(ip)
	if !isTeamAddress || ipTeam == team {
		return statusOK, ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if actual, found := s.stationOf(ipTeam); found {
		return statusWrongStation, actual.String()
	}
	return statusWrongStation, "?"
}

func (s *Server) stationOf(team int) (field.Station, bool) {
	if team == 0 {
		return 0, false
	}
	for i, control := range s.frame.Stations {
		if control.Team == team {
			return field.Station(i), true
		}
	}
	return 0, false
}

// reject tells the Driver Station why it was refused and holds the socket until
// it leaves. Update closes these sockets when assignments change, so a team
// connected early gets accepted as soon as its match loads.
func (s *Server) reject(tcp net.Conn, greeting hello, status byte, buffer []byte) {
	_ = tcp.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := tcp.Write(encodeAssign(greeting.legacy, 0, status, 0, false)); err != nil {
		return
	}
	s.mu.Lock()
	s.rejected[tcp] = struct{}{}
	s.mu.Unlock()
	for {
		if _, err := readTagged(tcp, buffer); err != nil {
			break
		}
	}
	s.mu.Lock()
	delete(s.rejected, tcp)
	s.mu.Unlock()
}

func (s *Server) statusLoop(udp *net.UDPConn) {
	buffer := make([]byte, 1500)
	for {
		count, source, err := udp.ReadFromUDPAddrPort(buffer)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.cfg.Log.Warn("status read failed", "error", err)
			continue
		}
		report, err := decodeStatus(buffer[:count])
		if err != nil && report.team == 0 {
			continue
		}
		s.applyStatus(report, source.Addr().Unmap())
	}
}

func (s *Server) applyStatus(report statusReport, source netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	station, ok := s.stationOf(report.team)
	if !ok {
		return
	}
	conn := s.stations[station]
	// Only the machine holding the TCP session may report for its team, so a
	// device elsewhere on the network cannot make a robot look connected.
	if conn == nil || conn.team != report.team || conn.ip != source {
		return
	}
	conn.lastSeen = time.Now()
	conn.link.DS = true
	conn.link.Rio = report.rio
	conn.link.Radio = report.radio
	conn.link.Robot = report.robot
	if report.robot {
		conn.link.BatteryVolts = report.batteryVolts
	} else {
		conn.link.BatteryVolts = 0
	}
	if report.hasHealth {
		conn.link.MissedPackets = report.missedPackets
		conn.link.TripTimeMs = report.tripTimeMs
	}
}

type outbound struct {
	target  netip.AddrPort
	data    []byte
	team    int
	tcp     net.Conn
	tcpData []byte
}

// SendIntervals is the gap between rounds of control packets. State changes send
// early, so short gaps are normal; long ones mean packets left late.
func (s *Server) SendIntervals() diag.Summary {
	return s.sendIntervals.Summary()
}

func (s *Server) sendLoop(ctx context.Context, udp *net.UDPConn) {
	ticker := time.NewTicker(s.cfg.SendPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}
		s.sendIntervals.Mark(time.Now())
		// Sockets are written outside the lock so a slow send never holds up the
		// control loop's Update.
		for _, packet := range s.buildPackets() {
			if _, err := udp.WriteToUDPAddrPort(packet.data, packet.target); err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				s.cfg.Log.Debug("control packet failed", "team", packet.team, "error", err)
			}
			if packet.tcpData != nil {
				_ = packet.tcp.SetWriteDeadline(time.Now().Add(tcpWriteTimeout))
				if _, err := packet.tcp.Write(packet.tcpData); err != nil {
					s.cfg.Log.Debug("game data packet failed", "team", packet.team, "error", err)
				}
			}
		}
	}
}

func (s *Server) buildPackets() []outbound {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	packets := make([]outbound, 0, field.NumStations)
	for i, conn := range s.stations {
		if conn == nil {
			continue
		}
		packet := outbound{
			target: conn.control,
			data:   encodeControl(conn.packetCount, field.Station(i), s.frame, now, conn.legacy),
			team:   conn.team,
		}
		if conn.legacy {
			if conn.sentData != s.frame.GameData {
				conn.sentData = s.frame.GameData
				packet.tcp = conn.tcp
				packet.tcpData = encodeLegacyGameData(s.frame.GameData)
			}
		} else {
			packet.data = appendGameData(packet.data, s.frame.GameData)
		}
		packets = append(packets, packet)
		conn.packetCount++
	}
	return packets
}
