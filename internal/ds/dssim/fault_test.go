package dssim

import "testing"

func TestReportedModesAndBattery(t *testing.T) {
	simulator := New(Config{Team: 254})
	for _, test := range []struct {
		mode   string
		status byte
	}{{"disabled", 0x08}, {"auto", 0x10}, {"teleop", 0x20}, {"actual", 0x08}} {
		simulator.SetReportedMode(test.mode)
		packet := simulator.logPacket()
		if len(packet) != 9 || packet[1] != 7 || packet[2] != 22 || packet[8] != test.status {
			t.Fatalf("%s: %v", test.mode, packet)
		}
	}
	simulator.record(Control{Auto: true, Enabled: true})
	if simulator.logPacket()[8] != 0x10 {
		t.Fatal("actual mode did not follow control")
	}
	simulator.SetBatteryVolts(11.75)
	packet := simulator.statusPacket()
	if packet[6] != 11 || packet[7] != 192 {
		t.Fatal(packet)
	}
	simulator.SetRobotLinked(false)
	if simulator.statusPacket()[3]&0x28 != 0 {
		t.Fatal("robot flags remained linked")
	}
}
