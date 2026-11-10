package dssim

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestUDPStatusFaults(t *testing.T) {
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	simulator := New(Config{Team: 254, StatusAddr: receiver.LocalAddr().String()})
	simulator.SetPacketLoss(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); simulator.sendStatus(ctx) }()
	buffer := make([]byte, 128)
	_ = receiver.SetReadDeadline(time.Now().Add(3 * statusPeriod))
	if _, _, err := receiver.ReadFromUDP(buffer); err == nil {
		t.Fatal("100 percent loss forwarded status")
	}
	simulator.SetPacketLoss(0)
	simulator.SetLatency(10 * time.Millisecond)
	_ = receiver.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := receiver.ReadFromUDP(buffer); err != nil {
		t.Fatal(err)
	}
	simulator.SetConnected(false)
	cancel()
	<-done
	status := simulator.Status()
	if status.PacketsSent == 0 || status.PacketsDropped == 0 {
		t.Fatal(status)
	}
}
