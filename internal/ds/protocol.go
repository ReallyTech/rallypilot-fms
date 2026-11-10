// Package ds speaks the Driver Station field protocol.
//
// The wire format follows the behaviour of Cheesy Arena's implementation and
// still needs confirming against a real Driver Station.
package ds

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

const (
	// DefaultTCPPort is where Driver Stations connect to the field.
	DefaultTCPPort = 1750
	// DefaultStatusPort is where Driver Stations send status packets.
	DefaultStatusPort = 1160
	// DefaultControlPort is where a Driver Station listens for control packets
	// unless its handshake names another port.
	DefaultControlPort = 1121
	// LiteControlPort is where an older Driver Station listens in lite mode, in
	// which it asks the team before joining and keeps its own stop key.
	LiteControlPort = 1120

	tcpReadTimeout = 5 * time.Second
	udpLinkTimeout = time.Second
	maxTCPPacket   = 4096
)

// TCP packet types.
const (
	typeEventName    = 20
	typeLog          = 22
	typeLegacyHello  = 24
	typeLegacyAssign = 25
	typeLegacyData   = 28
	typeKeepalive    = 29
	typeHello        = 30
	typeAssign       = 31
)

// Station status codes sent in an assignment packet.
const (
	statusOK           = 0
	statusWrongStation = 1
	statusNotInMatch   = 2
	statusInvalidTeam  = 3
)

// Bits of the control packet's status byte.
const (
	controlAuto    = 0x02
	controlEnabled = 0x04
	// controlRefereeEStop is read only by current Driver Stations.
	controlRefereeEStop = 0x20
	controlAStop        = 0x40
	controlEStop        = 0x80
)

// assignFlagLite in a current Driver Station's assignment asks for lite mode.
const assignFlagLite = 0x01

// Bits of the status packet's link byte.
const (
	linkRio   = 0x08
	linkRadio = 0x10
	linkRobot = 0x20
)

const (
	controlPacketLength = 22
	statusPacketMinimum = 8
	statusTagHealth     = 1
	statusTagHealthSize = 6
	eventNameMaxLength  = 62
	controlTagGameData  = 32
	gameDataMaxLength   = 8
)

func matchTypeCode(t field.MatchType) byte {
	switch t {
	case field.MatchPractice:
		return 1
	case field.MatchQualification:
		return 2
	case field.MatchPlayoff:
		return 3
	}
	return 0
}

// encodeControl builds the UDP packet telling a Driver Station what to do.
func encodeControl(count uint16, station field.Station, frame field.Frame, now time.Time, legacy bool) []byte {
	control := frame.Stations[station]
	packet := make([]byte, controlPacketLength)
	binary.BigEndian.PutUint16(packet[0:], count)
	// packet[2] is the protocol version, zero. packet[4] is unused.
	if control.RefereeEStop && control.EStop && !legacy {
		packet[3] |= controlRefereeEStop
	}
	if control.Auto {
		packet[3] |= controlAuto
	}
	if control.Enabled {
		packet[3] |= controlEnabled
	}
	if control.AStop {
		packet[3] |= controlAStop
	}
	if control.EStop {
		packet[3] |= controlEStop
	}
	packet[5] = byte(station)
	packet[6] = matchTypeCode(frame.MatchType)
	binary.BigEndian.PutUint16(packet[7:], uint16(frame.MatchNumber))
	packet[9] = byte(max(frame.ReplayNumber, 1))
	binary.BigEndian.PutUint32(packet[10:], uint32(now.Nanosecond()/1000))
	packet[14] = byte(now.Second())
	packet[15] = byte(now.Minute())
	packet[16] = byte(now.Hour())
	packet[17] = byte(now.Day())
	packet[18] = byte(now.Month())
	packet[19] = byte(now.Year() - 1900)
	binary.BigEndian.PutUint16(packet[20:], uint16(frame.SecondsRemaining))
	return packet
}

// appendGameData adds game data to a control packet. Only current Driver
// Stations read it there; older ones get encodeLegacyGameData over TCP.
func appendGameData(packet []byte, data string) []byte {
	if data == "" {
		return packet
	}
	data = data[:min(len(data), gameDataMaxLength)]
	packet = append(packet, byte(len(data)+1), controlTagGameData)
	return append(packet, data...)
}

func encodeLegacyGameData(data string) []byte {
	packet := []byte{0, byte(len(data) + 2), typeLegacyData, byte(len(data))}
	return append(packet, data...)
}

// statusReport is the content of a Driver Station's UDP status packet.
type statusReport struct {
	team          int
	rio           bool
	radio         bool
	robot         bool
	batteryVolts  float64
	hasHealth     bool
	missedPackets int
	tripTimeMs    int
}

var errShortStatus = errors.New("status packet too short")

func decodeStatus(packet []byte) (statusReport, error) {
	if len(packet) < statusPacketMinimum {
		return statusReport{}, errShortStatus
	}
	report := statusReport{
		team:         int(binary.BigEndian.Uint16(packet[4:])),
		rio:          packet[3]&linkRio != 0,
		radio:        packet[3]&linkRadio != 0,
		robot:        packet[3]&linkRobot != 0,
		batteryVolts: float64(packet[6]) + float64(packet[7])/256,
	}
	for index := statusPacketMinimum; index < len(packet); {
		length := int(packet[index])
		index++
		if length == 0 {
			continue
		}
		if index+length > len(packet) {
			return report, fmt.Errorf("status tag overruns packet")
		}
		if packet[index] == statusTagHealth && length == statusTagHealthSize {
			report.hasHealth = true
			report.missedPackets = int(binary.BigEndian.Uint16(packet[index+1:]))
			report.tripTimeMs = int(packet[index+5])
		}
		index += length
	}
	return report, nil
}

// hello is a Driver Station's first TCP packet.
type hello struct {
	team        int
	controlPort int
	legacy      bool
	validTeam   bool
}

func decodeHello(packet []byte) (hello, error) {
	if len(packet) < 5 {
		return hello{}, fmt.Errorf("hello packet too short: %d bytes", len(packet))
	}
	switch packet[2] {
	case typeLegacyHello:
		return hello{
			team:        int(binary.BigEndian.Uint16(packet[3:])),
			controlPort: DefaultControlPort,
			legacy:      true,
			validTeam:   true,
		}, nil
	case typeHello:
		if len(packet) < 7 {
			return hello{}, fmt.Errorf("hello packet too short: %d bytes", len(packet))
		}
		teamLength := int(packet[6])
		if len(packet) < 7+teamLength {
			return hello{}, fmt.Errorf("hello team number overruns packet")
		}
		result := hello{controlPort: int(binary.BigEndian.Uint16(packet[3:]))}
		if result.controlPort == 0 {
			result.controlPort = DefaultControlPort
		}
		team, err := strconv.Atoi(string(packet[7 : 7+teamLength]))
		if err == nil && team >= 0 && team <= 65535 {
			result.team = team
			result.validTeam = true
		}
		return result, nil
	}
	return hello{}, fmt.Errorf("unexpected hello packet type %d", packet[2])
}

// encodeAssign builds the reply telling a Driver Station its station and status.
func encodeAssign(legacy bool, station field.Station, status byte, team int, lite bool) []byte {
	if legacy {
		return []byte{0, 3, typeLegacyAssign, byte(station), status}
	}
	var flags byte
	if lite {
		flags |= assignFlagLite
	}
	return []byte{0, 6, typeAssign, byte(station), status, flags, byte(team >> 8), byte(team)}
}

// encodeEventName returns nil when no usable name remains. Driver Stations
// expect the event code without its leading year.
func encodeEventName(name string) []byte {
	start := 0
	for start < len(name) && name[start] >= '0' && name[start] <= '9' {
		start++
	}
	name = name[start:]
	name = name[:min(len(name), eventNameMaxLength)]
	if name == "" {
		return nil
	}
	packet := []byte{0, byte(len(name) + 2), typeEventName, byte(len(name))}
	return append(packet, name...)
}

// readTagged reads one length-prefixed TCP packet including its length bytes.
func readTagged(conn net.Conn, buffer []byte) ([]byte, error) {
	if err := conn.SetReadDeadline(time.Now().Add(tcpReadTimeout)); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(conn, buffer[:2]); err != nil {
		return nil, err
	}
	length := int(binary.BigEndian.Uint16(buffer))
	if 2+length > len(buffer) {
		return nil, fmt.Errorf("packet of %d bytes exceeds buffer", length)
	}
	if length < 1 {
		return nil, errors.New("empty packet")
	}
	if _, err := io.ReadFull(conn, buffer[2:2+length]); err != nil {
		return nil, err
	}
	return buffer[:2+length], nil
}

// teamFromAddress reads the team out of a 10.TE.AM.x address.
func teamFromAddress(ip net.IP) (int, bool) {
	v4 := ip.To4()
	if v4 == nil || v4[0] != 10 {
		return 0, false
	}
	return int(v4[1])*100 + int(v4[2]), true
}

// Bits of the DS status byte in a TCP log packet (type 22), the Driver Station's
// own view of its robot mode. The byte sits at offset 8 of the framed packet,
// counting the two length bytes.
const (
	logTeleop        = 0x20
	logAuto          = 0x10
	logDisabled      = 0x08
	logStatusOffset  = 8
	logPacketMinimum = logStatusOffset + 1
)

// decodeLog reads the Driver Station's reported mode from a log packet.
func decodeLog(packet []byte) (field.DSReported, error) {
	if len(packet) < logPacketMinimum {
		return field.DSReported{}, errors.New("log packet too short")
	}
	status := packet[logStatusOffset]
	return field.DSReported{
		Valid:   true,
		Auto:    status&logAuto != 0,
		Teleop:  status&logTeleop != 0,
		Enabled: status&logDisabled == 0,
	}, nil
}
