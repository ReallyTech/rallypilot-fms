package ds

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

func TestEncodeControlLayout(t *testing.T) {
	var frame field.Frame
	frame.MatchType = field.MatchQualification
	frame.MatchNumber = 0x0102
	frame.SecondsRemaining = 0x0304
	frame.Stations[field.B2] = field.Control{Team: 254, Auto: true, Enabled: true}

	now := time.Date(2026, time.March, 14, 15, 9, 26, 535000, time.UTC)
	got := encodeControl(0xABCD, field.B2, frame, now, false)
	want := []byte{
		0xAB, 0xCD, // Packet count.
		0,          // Protocol version.
		0x06,       // Auto and enabled.
		0,          // Unused.
		4,          // Station B2.
		2,          // Qualification.
		0x01, 0x02, // Match number.
		1,                // Replay.
		0, 0, 0x02, 0x17, // 535 microseconds.
		26, 9, 15, 14, 3, 126, // Second, minute, hour, day, month, year-1900.
		0x03, 0x04, // Seconds remaining.
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got  % x\nwant % x", got, want)
	}
}

func TestEncodeControlStatusBits(t *testing.T) {
	cases := []struct {
		control field.Control
		want    byte
	}{
		{field.Control{}, 0},
		{field.Control{Auto: true}, 0x02},
		{field.Control{Enabled: true}, 0x04},
		{field.Control{AStop: true}, 0x40},
		{field.Control{EStop: true}, 0x80},
	}
	for _, c := range cases {
		var frame field.Frame
		frame.Stations[field.R1] = c.control
		if got := encodeControl(0, field.R1, frame, time.Now(), false)[3]; got != c.want {
			t.Errorf("%+v: status = %#x, want %#x", c.control, got, c.want)
		}
	}
}

func TestMatchTypeCodes(t *testing.T) {
	want := map[field.MatchType]byte{
		field.MatchTest: 0, field.MatchPractice: 1, field.MatchQualification: 2, field.MatchPlayoff: 3,
	}
	for matchType, code := range want {
		if got := matchTypeCode(matchType); got != code {
			t.Errorf("%s = %d, want %d", matchType, got, code)
		}
	}
}

func TestDecodeStatus(t *testing.T) {
	packet := []byte{
		0, 1, 0, linkRio | linkRadio | linkRobot,
		0x00, 0xFE, // Team 254.
		12, 128, // 12.5 volts.
		0,                 // Zero-length tag is skipped.
		3, 99, 0xAA, 0xBB, // Unknown tag is skipped.
		6, 1, 0x01, 0x02, 0, 0, 37, // Health tag.
	}
	report, err := decodeStatus(packet)
	if err != nil {
		t.Fatal(err)
	}
	if report.team != 254 || !report.rio || !report.radio || !report.robot || report.batteryVolts != 12.5 {
		t.Errorf("report = %+v", report)
	}
	if !report.hasHealth || report.missedPackets != 258 || report.tripTimeMs != 37 {
		t.Errorf("health = %+v", report)
	}
}

func TestDecodeStatusRejectsBadInput(t *testing.T) {
	if _, err := decodeStatus(make([]byte, 7)); err == nil {
		t.Error("short packet accepted")
	}
	if _, err := decodeStatus([]byte{0, 0, 0, 0, 0, 1, 0, 0, 200, 1}); err == nil {
		t.Error("overrunning tag accepted")
	}
}

func TestDecodeHello(t *testing.T) {
	legacy, err := decodeHello([]byte{0, 3, typeLegacyHello, 0x00, 0xFE})
	if err != nil || !legacy.legacy || legacy.team != 254 || legacy.controlPort != DefaultControlPort || !legacy.validTeam {
		t.Errorf("legacy = %+v err=%v", legacy, err)
	}

	modern, err := decodeHello([]byte{0, 8, typeHello, 0x12, 0x34, 0, 3, '2', '5', '4'})
	if err != nil || modern.legacy || modern.team != 254 || modern.controlPort != 0x1234 || !modern.validTeam {
		t.Errorf("modern = %+v err=%v", modern, err)
	}

	badTeam, err := decodeHello([]byte{0, 7, typeHello, 0x12, 0x34, 0, 2, 'x', 'y'})
	if err != nil || badTeam.validTeam {
		t.Errorf("bad team = %+v err=%v", badTeam, err)
	}

	for name, packet := range map[string][]byte{
		"short":       {0, 1, typeHello},
		"wrong type":  {0, 3, 99, 0, 1},
		"truncated":   {0, 6, typeHello, 0, 1, 0, 9, '2'},
		"modern-only": {0, 3, typeHello, 0, 1},
	} {
		if _, err := decodeHello(packet); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestEncodeAssign(t *testing.T) {
	if got, want := encodeAssign(false, field.B1, statusOK, 0x0102, false), []byte{0, 6, typeAssign, 3, 0, 0, 1, 2}; !bytes.Equal(got, want) {
		t.Errorf("modern = %v", got)
	}
	if got, want := encodeAssign(true, field.R2, statusWrongStation, 254, true), []byte{0, 3, typeLegacyAssign, 1, 1}; !bytes.Equal(got, want) {
		t.Errorf("legacy = %v", got)
	}
	if got, want := encodeAssign(false, field.R1, statusOK, 254, true), []byte{0, 6, typeAssign, 0, 0, assignFlagLite, 0, 254}; !bytes.Equal(got, want) {
		t.Errorf("modern lite = %v", got)
	}
}

func TestRefereeEStopReachesOnlyCurrentDriverStations(t *testing.T) {
	var frame field.Frame
	frame.Stations[field.R1] = field.Control{Team: 254, EStop: true, RefereeEStop: true}
	if got := encodeControl(0, field.R1, frame, time.Now(), false)[3]; got != controlEStop|controlRefereeEStop {
		t.Errorf("current DS status byte = %#x", got)
	}
	if got := encodeControl(0, field.R1, frame, time.Now(), true)[3]; got != controlEStop {
		t.Errorf("legacy DS status byte = %#x", got)
	}
}

func TestEncodeEventName(t *testing.T) {
	if got, want := encodeEventName("2026casj"), append([]byte{0, 6, typeEventName, 4}, "casj"...); !bytes.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if encodeEventName("2026") != nil || encodeEventName("") != nil {
		t.Error("names with nothing after the year must send no packet")
	}
	long := encodeEventName(string(bytes.Repeat([]byte{'a'}, 100)))
	if long[3] != eventNameMaxLength || len(long) != 4+eventNameMaxLength {
		t.Errorf("long name not capped: header %v", long[:4])
	}
}

func TestTeamFromAddress(t *testing.T) {
	cases := []struct {
		ip   string
		team int
		ok   bool
	}{
		{"10.2.54.100", 254, true},
		{"10.16.78.5", 1678, true},
		{"10.0.100.5", 100, true},
		{"127.0.0.1", 0, false},
		{"192.168.1.5", 0, false},
	}
	for _, c := range cases {
		team, ok := teamFromAddress(net.ParseIP(c.ip))
		if team != c.team || ok != c.ok {
			t.Errorf("%s = %d %v", c.ip, team, ok)
		}
	}
}

func TestDecodeLog(t *testing.T) {
	cases := []struct {
		name                  string
		status                byte
		auto, teleop, enabled bool
	}{
		{"unknown enabled", 0, false, false, true},
		{"auto", logAuto, true, false, true},
		{"teleop", logTeleop, false, true, true},
		{"disabled", logDisabled, false, false, false},
		{"combined", logAuto | logTeleop | logDisabled, true, true, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			packet := make([]byte, logPacketMinimum)
			packet[logStatusOffset] = test.status
			report, err := decodeLog(packet)
			if err != nil || !report.Valid || report.Auto != test.auto || report.Teleop != test.teleop || report.Enabled != test.enabled {
				t.Fatalf("report %+v, error %v", report, err)
			}
		})
	}
	if report, err := decodeLog(make([]byte, logPacketMinimum-1)); err == nil || report.Valid {
		t.Fatalf("short log: %+v, %v", report, err)
	}
}
