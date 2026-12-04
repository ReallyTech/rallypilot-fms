package teamsign

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

const (
	// statusFresh is how long a status counts; agents send one every 2 seconds.
	statusFresh = 5 * time.Second
	// eStopStuckAfter is how long an E-stop held by a connected board takes to
	// suggest a supply or wiring fault, which can read as a held press.
	eStopStuckAfter = 10 * time.Second
	outgoingQueue   = 32
	maxIdentify     = 60
	maxBrightness   = 100
	maxVolume       = 100
)

// Connection is one agent's link to FMS, paired or waiting to be.
type Connection struct {
	code        string
	ip          string
	connectedAt time.Time
	out         chan any
	done        chan struct{}
	closeOnce   sync.Once
	closeCode   int

	// The rest is guarded by the hub's lock.
	sign        *Sign
	hello       *Hello
	status      json.RawMessage
	statusAt    time.Time
	buttons     Buttons
	countsKnown bool
	lastEStop   uint32
	lastAStop   uint32
	eStopSince  time.Time
}

// Messages carries what FMS sends this agent.
func (c *Connection) Messages() <-chan any { return c.out }

// Done is closed when FMS ends the connection; CloseCode says why.
func (c *Connection) Done() <-chan struct{} { return c.done }

// CloseCode is the WebSocket close code to end the connection with.
func (c *Connection) CloseCode() int { return c.closeCode }

func (c *Connection) close(code int) {
	c.closeOnce.Do(func() {
		c.closeCode = code
		close(c.done)
	})
}

func (c *Connection) send(message any) {
	select {
	case c.out <- message:
	default:
		// A stuck agent misses messages; assign is sent again when it reconnects.
	}
}

// counts are a sign's press totals across agent restarts.
type counts struct {
	eStop uint32
	aStop uint32
}

// lastSeen is what FMS last knew of a sign that is now offline.
type lastSeen struct {
	at     time.Time
	ip     string
	hello  *Hello
	status json.RawMessage
}

// Hub holds every agent connection, pairs new signs and reports their buttons.
type Hub struct {
	store *Store
	log   *slog.Logger
	now   func() time.Time

	mu          sync.Mutex
	connections map[*Connection]bool
	totals      map[string]*counts
	seen        map[string]lastSeen
}

// NewHub returns a hub over the stored signs.
func NewHub(store *Store, log *slog.Logger) *Hub {
	return &Hub{
		store:       store,
		log:         log,
		now:         time.Now,
		connections: map[*Connection]bool{},
		totals:      map[string]*counts{},
		seen:        map[string]lastSeen{},
	}
}

func assignMessage(sign Sign) map[string]any {
	var station any
	if sign.Station != "" {
		station = sign.Station
	}
	return map[string]any{"type": "assign", "station": station, "name": sign.Name}
}

// Connect admits an agent: with a token it is a paired sign, with a code it waits
// to be paired. An unknown token is refused, so its agent shows a code again.
func (h *Hub) Connect(ctx context.Context, token, code, ip string) (*Connection, error) {
	connection := &Connection{ip: ip, connectedAt: h.now(), out: make(chan any, outgoingQueue), done: make(chan struct{})}
	switch {
	case token != "" && code != "":
		return nil, messages.Wrap(event.ErrInvalid, "teamsign.bad_message")
	case token != "":
		sign, err := h.store.Authenticate(ctx, token)
		if err != nil {
			return nil, err
		}
		connection.sign = &sign
	default:
		normalized, err := NormalizeCode(code)
		if err != nil {
			return nil, err
		}
		connection.code = normalized
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if connection.sign != nil {
		// A sign connecting again replaces its old connection.
		for other := range h.connections {
			if other.sign != nil && other.sign.ID == connection.sign.ID {
				other.close(1000)
			}
		}
		connection.send(assignMessage(*connection.sign))
	} else {
		connection.send(map[string]any{"type": "pending", "code": connection.code})
	}
	h.connections[connection] = true
	return connection, nil
}

// Disconnect forgets a connection, keeping what it last reported for the console.
func (h *Hub) Disconnect(connection *Connection) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.connections, connection)
	if connection.sign != nil {
		h.seen[connection.sign.ID] = lastSeen{at: h.now(), ip: connection.ip, hello: connection.hello, status: connection.status}
	}
	connection.close(1000)
}

// Receive handles one message from an agent.
func (h *Hub) Receive(ctx context.Context, connection *Connection, data []byte) error {
	var message incoming
	if err := json.Unmarshal(data, &message); err != nil {
		return messages.Wrap(event.ErrInvalid, "teamsign.bad_message")
	}
	switch message.Type {
	case "hello":
		hello, err := decodeHello(data)
		if err != nil {
			return err
		}
		h.mu.Lock()
		connection.hello = &hello
		// The agent restarted its press counts; the next status sets the base.
		connection.countsKnown = false
		sign := connection.sign
		h.mu.Unlock()
		if sign != nil && sign.DeviceID != hello.DeviceID {
			if err := h.store.SetDeviceID(ctx, sign.ID, hello.DeviceID); err != nil {
				h.log.Error("teamsign: remember the device", "sign", sign.ID, "error", err)
			}
			h.mu.Lock()
			connection.sign.DeviceID = hello.DeviceID
			h.mu.Unlock()
		}
	case "status":
		h.mu.Lock()
		defer h.mu.Unlock()
		connection.status = append(json.RawMessage(nil), data...)
		connection.statusAt = h.now()
		if message.Buttons != nil {
			h.countPresses(connection, *message.Buttons)
		}
	default:
		// Unknown messages are left for later agent versions.
	}
	return nil
}

// countPresses adds the presses since the last status to the sign's totals. A
// count that went down, after a restart, only sets a new base.
func (h *Hub) countPresses(connection *Connection, buttons Buttons) {
	connection.buttons = buttons
	if buttons.Connected && buttons.EStopPressed {
		if connection.eStopSince.IsZero() {
			connection.eStopSince = h.now()
		}
	} else {
		connection.eStopSince = time.Time{}
	}
	if connection.sign == nil {
		return
	}
	total := h.totals[connection.sign.ID]
	if total == nil {
		total = &counts{}
		h.totals[connection.sign.ID] = total
	}
	if connection.countsKnown {
		if buttons.EStopPresses >= connection.lastEStop {
			total.eStop += buttons.EStopPresses - connection.lastEStop
		}
		if buttons.AStopPresses >= connection.lastAStop {
			total.aStop += buttons.AStopPresses - connection.lastAStop
		}
	}
	connection.lastEStop, connection.lastAStop = buttons.EStopPresses, buttons.AStopPresses
	connection.countsKnown = true
}

// Buttons reports each station's stop buttons from the sign assigned to it. A
// sign that is offline or silent reads as unhealthy, which disables its robot.
func (h *Hub) Buttons() [field.NumStations]field.StopButtons {
	h.mu.Lock()
	defer h.mu.Unlock()
	var readings [field.NumStations]field.StopButtons
	now := h.now()
	for connection := range h.connections {
		if connection.sign == nil || connection.sign.Station == "" {
			continue
		}
		station, err := field.ParseStation(connection.sign.Station)
		if err != nil {
			continue
		}
		reading := field.StopButtons{
			Healthy:      connection.buttons.Connected && !connection.statusAt.IsZero() && now.Sub(connection.statusAt) < statusFresh,
			EStopPressed: connection.buttons.EStopPressed,
			AStopPressed: connection.buttons.AStopPressed,
		}
		if total := h.totals[connection.sign.ID]; total != nil {
			reading.EStopPresses, reading.AStopPresses = total.eStop, total.aStop
		}
		readings[station] = reading
	}
	return readings
}

// View is a sign as the console lists it.
type View struct {
	Sign
	Online      bool            `json:"online"`
	IP          string          `json:"ip,omitempty"`
	ConnectedAt int64           `json:"connectedAt,omitempty"`
	LastSeenAt  int64           `json:"lastSeenAt,omitempty"`
	Hello       *Hello          `json:"hello,omitempty"`
	Status      json.RawMessage `json:"status,omitempty"`
	StatusAt    int64           `json:"statusAt,omitempty"`
	// Fresh means a status arrived within the last few seconds.
	Fresh bool `json:"fresh"`
	// EStopStuck suggests a supply or wiring fault: an E-stop held this long on a
	// connected board is more often a fault than a press.
	EStopStuck bool `json:"eStopStuck"`
}

// Pending is an agent showing its pairing code.
type Pending struct {
	Code        string `json:"code"`
	IP          string `json:"ip"`
	ConnectedAt int64  `json:"connectedAt"`
	Hello       *Hello `json:"hello,omitempty"`
}

// List returns every paired sign, online or not, and every agent waiting to pair.
func (h *Hub) List(ctx context.Context) ([]View, []Pending, error) {
	signs, err := h.store.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	views := make([]View, 0, len(signs))
	for _, sign := range signs {
		view := View{Sign: sign}
		for connection := range h.connections {
			if connection.sign == nil || connection.sign.ID != sign.ID {
				continue
			}
			view.Online = true
			view.IP = connection.ip
			view.ConnectedAt = connection.connectedAt.UnixMilli()
			view.Hello = connection.hello
			view.Status = connection.status
			if !connection.statusAt.IsZero() {
				view.StatusAt = connection.statusAt.UnixMilli()
				view.Fresh = now.Sub(connection.statusAt) < statusFresh
			}
			view.EStopStuck = !connection.eStopSince.IsZero() && now.Sub(connection.eStopSince) >= eStopStuckAfter
		}
		if !view.Online {
			if seen, ok := h.seen[sign.ID]; ok {
				view.LastSeenAt = seen.at.UnixMilli()
				view.IP, view.Hello, view.Status = seen.ip, seen.hello, seen.status
			}
		}
		views = append(views, view)
	}
	pending := []Pending{}
	for connection := range h.connections {
		if connection.sign == nil {
			pending = append(pending, Pending{
				Code: connection.code, IP: connection.ip, ConnectedAt: connection.connectedAt.UnixMilli(), Hello: connection.hello,
			})
		}
	}
	slices.SortFunc(pending, func(a, b Pending) int { return int(a.ConnectedAt - b.ConnectedAt) })
	return views, pending, nil
}

// Pair turns the agent showing a code into a sign with a name and station.
func (h *Hub) Pair(ctx context.Context, code, name, station string) (Sign, error) {
	normalized, err := NormalizeCode(code)
	if err != nil {
		return Sign{}, err
	}
	h.mu.Lock()
	var waiting *Connection
	for connection := range h.connections {
		if connection.sign == nil && connection.code == normalized {
			waiting = connection
		}
	}
	deviceID := ""
	if waiting != nil && waiting.hello != nil {
		deviceID = waiting.hello.DeviceID
	}
	h.mu.Unlock()
	if waiting == nil {
		return Sign{}, messages.Wrap(event.ErrNotFound, "teamsign.code_not_found", "code", normalized)
	}
	sign, token, err := h.store.Create(ctx, name, station, deviceID, h.now())
	if err != nil {
		return Sign{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	paired := sign
	waiting.sign = &paired
	waiting.code = ""
	waiting.send(map[string]any{"type": "paired", "signId": sign.ID, "token": token})
	waiting.send(assignMessage(sign))
	return sign, nil
}

// Change renames a sign or moves it; the agent hears its new assignment at once.
func (h *Hub) Change(ctx context.Context, id, name, station string) (Sign, error) {
	sign, err := h.store.Change(ctx, id, name, station)
	if err != nil {
		return Sign{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for connection := range h.connections {
		if connection.sign != nil && connection.sign.ID == id {
			updated := sign
			connection.sign = &updated
			connection.send(assignMessage(sign))
		}
	}
	return sign, nil
}

// Delete unpairs a sign; its agent is told, then disconnected.
func (h *Hub) Delete(ctx context.Context, id string) error {
	if err := h.store.Delete(ctx, id); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.totals, id)
	delete(h.seen, id)
	for connection := range h.connections {
		if connection.sign != nil && connection.sign.ID == id {
			connection.send(map[string]any{"type": "unpaired"})
			connection.close(CloseUnpaired)
		}
	}
	return nil
}

// online finds the connected agent of a sign.
func (h *Hub) online(id string) *Connection {
	for connection := range h.connections {
		if connection.sign != nil && connection.sign.ID == id {
			return connection
		}
	}
	return nil
}

func (h *Hub) sendTo(id string, message map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	connection := h.online(id)
	if connection == nil {
		return messages.Wrap(event.ErrConflict, "teamsign.offline")
	}
	connection.send(message)
	return nil
}

// Identify makes a sign show its name in large type and flash its LEDs.
func (h *Hub) Identify(id string, seconds int) error {
	if seconds < 1 || seconds > maxIdentify {
		return messages.Wrap(event.ErrInvalid, "teamsign.identify_seconds", "max", maxIdentify)
	}
	return h.sendTo(id, map[string]any{"type": "identify", "seconds": seconds})
}

// SetBrightness sets a sign's backlight, where it has one.
func (h *Hub) SetBrightness(id string, percent int) error {
	if percent < 0 || percent > maxBrightness {
		return messages.Wrap(event.ErrInvalid, "teamsign.brightness")
	}
	return h.sendTo(id, map[string]any{"type": "set", "brightness": percent})
}

// soundSign checks that a sign, if online, can play the match sounds; an offline
// sign is left for sendTo to report.
func (h *Hub) soundSign(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	connection := h.online(id)
	if connection != nil && !hasCapability(connection.hello, CapabilitySound) {
		return messages.Wrap(event.ErrInvalid, "teamsign.no_sound")
	}
	return nil
}

// SetSound changes a sign's match sound volume, turns its match sounds on or
// off, or both; the sign keeps the setting.
func (h *Hub) SetSound(id string, volume *int, enabled *bool) error {
	if volume == nil && enabled == nil {
		return messages.Wrap(event.ErrInvalid, "teamsign.sound_empty")
	}
	if volume != nil && (*volume < 0 || *volume > maxVolume) {
		return messages.Wrap(event.ErrInvalid, "teamsign.volume")
	}
	if err := h.soundSign(id); err != nil {
		return err
	}
	message := map[string]any{"type": "set"}
	if volume != nil {
		message["volume"] = *volume
	}
	if enabled != nil {
		message["matchSounds"] = *enabled
	}
	return h.sendTo(id, message)
}

// TestSound plays one match sound on a sign now, even with its match sounds off.
func (h *Hub) TestSound(id, sound string) error {
	if !slices.Contains(TestSounds, sound) {
		return messages.Wrap(event.ErrInvalid, "teamsign.unknown_sound")
	}
	if err := h.soundSign(id); err != nil {
		return err
	}
	return h.sendTo(id, map[string]any{"type": "testSound", "sound": sound})
}

// SetDisplayPower turns one of a sign's screens on or off.
func (h *Hub) SetDisplayPower(id, output string, on bool) error {
	h.mu.Lock()
	connection := h.online(id)
	known := connection != nil && connection.hello != nil && slices.Contains(connection.hello.Outputs, output)
	h.mu.Unlock()
	if connection != nil && !known {
		return messages.Wrap(event.ErrInvalid, "teamsign.unknown_output", "output", output)
	}
	return h.sendTo(id, map[string]any{"type": "set", "displayPower": map[string]bool{output: on}})
}

// ForceScreen holds a sign on one screen; empty lets it follow FMS again.
func (h *Hub) ForceScreen(id, screen string) error {
	var value any
	if screen != "" {
		if !slices.Contains(forcedScreens, screen) {
			return messages.Wrap(event.ErrInvalid, "teamsign.unknown_screen")
		}
		value = screen
	}
	return h.sendTo(id, map[string]any{"type": "forceScreen", "screen": value})
}
