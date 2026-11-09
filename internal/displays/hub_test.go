package displays

import (
	"errors"
	"fmt"
	"testing"
)

func mustAdd(t *testing.T, hub *Hub, config Display, code, ip string) *Connection {
	t.Helper()
	connection, err := hub.Add(config, code, ip, "test")
	if err != nil {
		t.Fatal(err)
	}
	return connection
}

func TestReloadLeavesOneRow(t *testing.T) {
	hub := NewHub()
	pit := Display{ID: "pit-1", Type: "rankings"}
	first := mustAdd(t, hub, pit, "ABCD", "10.0.0.1")
	hub.Disconnected(first)
	mustAdd(t, hub, pit, "ABCD", "10.0.0.1")
	if rows := hub.ByDevice()["10.0.0.1"]; len(rows) != 1 || !rows[0].Online {
		t.Errorf("rows = %+v", rows)
	}

	// An unassigned window is recognized by its pairing code.
	unassigned := mustAdd(t, hub, Display{}, "EFGH", "10.0.0.2")
	hub.Disconnected(unassigned)
	if rows := hub.ByDevice()["10.0.0.2"]; len(rows) != 1 || rows[0].Online {
		t.Errorf("offline display must stay listed: %+v", rows)
	}
	mustAdd(t, hub, Display{}, "EFGH", "10.0.0.2")
	if rows := hub.ByDevice()["10.0.0.2"]; len(rows) != 1 {
		t.Errorf("rows = %+v", rows)
	}
}

func TestTwoWindowsAreSeparate(t *testing.T) {
	hub := NewHub()
	left := mustAdd(t, hub, Display{}, "AAAA", "10.0.0.1")
	right := mustAdd(t, hub, Display{}, "BBBB", "10.0.0.1")
	audience := Display{ID: "main", Type: "audience"}
	if !hub.Assign("AAAA", "", audience) {
		t.Fatal("no match for pairing code")
	}
	if left.ID != "main" || right.ID != "" {
		t.Errorf("left %q right %q", left.ID, right.ID)
	}
	if message := <-left.Messages(); message.Type != MessagePair || message.Display.ID != "main" {
		t.Errorf("message = %+v", message)
	}
	if hub.Assign("ZZZZ", "", audience) || hub.HasTarget("ZZZZ", "") {
		t.Error("matched a code nobody has")
	}
	if !hub.HasTarget("", right.Token) {
		t.Error("token should match")
	}
}

func TestSendReachesMirrorsAndUpdatesConfig(t *testing.T) {
	hub := NewHub()
	wall := Display{ID: "wall", Type: "wall"}
	first := mustAdd(t, hub, wall, "AAAA", "10.0.0.1")
	second := mustAdd(t, hub, wall, "BBBB", "10.0.0.2")
	offline := mustAdd(t, hub, wall, "CCCC", "10.0.0.3")
	hub.Disconnected(offline)
	changed := Display{ID: "wall", Type: "rankings"}
	hub.Send("wall", Message{Type: MessageConfig, Display: &changed})
	for _, connection := range []*Connection{first, second} {
		if message := <-connection.Messages(); message.Display.Type != "rankings" {
			t.Errorf("message = %+v", message)
		}
		if connection.Config.Type != "rankings" {
			t.Errorf("config = %+v", connection.Config)
		}
	}
	if len(offline.Messages()) != 0 {
		t.Error("sent to an offline browser")
	}
	// A browser far behind must not hold up the operator.
	for range sendBuffer * 2 {
		hub.Send("wall", Message{Type: MessageReload})
	}
}

func TestConnectionLimits(t *testing.T) {
	hub := NewHub()
	for i := range maxOnlinePerDevice {
		mustAdd(t, hub, Display{}, fmt.Sprintf("C%03d", i), "10.0.0.1")
	}
	if _, err := hub.Add(Display{}, "", "10.0.0.1", "test"); !errors.Is(err, ErrTooManyConnections) {
		t.Errorf("err = %v", err)
	}
	if _, err := hub.Add(Display{}, "", "10.0.0.2", "test"); err != nil {
		t.Errorf("another device: %v", err)
	}
}

func TestSeenBoundsViewport(t *testing.T) {
	hub := NewHub()
	connection := mustAdd(t, hub, Display{}, "", "10.0.0.1")
	hub.Seen(connection, 1920, 1080)
	hub.Seen(connection, maxViewportSide+1, -1)
	if connection.Width != 1920 || connection.Height != 1080 {
		t.Errorf("viewport = %dx%d", connection.Width, connection.Height)
	}
}

func TestPairingCode(t *testing.T) {
	for _, good := range []string{"", "ABCD", "H2N9"} {
		if err := CheckCode(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{"ABC", "ABCDE", "abcd", "AB0D", "ABID", "../x"} {
		if err := CheckCode(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
