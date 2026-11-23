package displays

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"regexp"
	"sync"
	"time"
)

const (
	maxOnline          = 256
	maxOnlinePerDevice = 16
	maxViewportSide    = 16384
	sendBuffer         = 16
	tokenBytes         = 16
)

// ErrTooManyConnections refuses a browser when the limits are reached, since connecting
// needs no login.
var ErrTooManyConnections = errors.New(messages.New("display.too_many_connections").String())

var pairingCodePattern = regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}$`)

// Message kinds sent to a display.
const (
	MessageConfig    = "config"
	MessagePair      = "pair"
	MessageReload    = "reload"
	MessageIdentify  = "identify"
	MessageHeartbeat = "heartbeat"
)

// Message is one instruction to a display.
type Message struct {
	Type    string   `json:"type"`
	Display *Display `json:"display,omitempty"`
	IP      string   `json:"ip,omitempty"`
	// ServerTimeMs lets a display count down by the server's clock, not its own.
	ServerTimeMs int64 `json:"serverTimeMs,omitempty"`
}

// Connection is one browser window showing a display.
type Connection struct {
	Token       string    `json:"token"`
	ID          string    `json:"id"`
	Code        string    `json:"code"`
	IP          string    `json:"ip"`
	UserAgent   string    `json:"userAgent"`
	Config      Display   `json:"config"`
	ConnectedAt time.Time `json:"connectedAt"`
	LastSeen    time.Time `json:"lastSeen"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Online      bool      `json:"online"`

	send chan Message
}

// Messages delivers what the server wants this connection to do.
func (c *Connection) Messages() <-chan Message {
	return c.send
}

// Hub tracks the browsers now showing displays. It lives in memory: a display that
// reconnects after a restart announces itself again.
type Hub struct {
	mu          sync.Mutex
	connections map[string]*Connection
}

// NewHub returns an empty Hub.
func NewHub() *Hub {
	return &Hub{connections: map[string]*Connection{}}
}

// CheckCode refuses a pairing code that could not have come from a display page.
func CheckCode(code string) error {
	if code != "" && !pairingCodePattern.MatchString(code) {
		return ErrInvalid
	}
	return nil
}

// Add registers a browser. Its own older offline entries go, so reloading a screen
// leaves one row on the supervision page rather than a growing list.
func (h *Hub) Add(config Display, code, ip, userAgent string) (*Connection, error) {
	random := make([]byte, tokenBytes)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	online, onDevice := 0, 0
	for token, existing := range h.connections {
		if existing.Online {
			online++
			if existing.IP == ip {
				onDevice++
			}
			continue
		}
		sameDisplay := config.ID != "" && existing.ID == config.ID
		sameWindow := code != "" && existing.Code == code && existing.IP == ip
		if sameDisplay || sameWindow {
			delete(h.connections, token)
		}
	}
	if online >= maxOnline || onDevice >= maxOnlinePerDevice {
		return nil, ErrTooManyConnections
	}
	now := time.Now()
	connection := &Connection{
		Token: hex.EncodeToString(random), ID: config.ID, Code: code, IP: ip, UserAgent: userAgent, Config: config,
		ConnectedAt: now, LastSeen: now, Online: true, send: make(chan Message, sendBuffer),
	}
	h.connections[connection.Token] = connection
	return connection, nil
}

// Disconnected marks a browser gone. It stays listed so operators can see how long a
// screen has been offline.
func (h *Hub) Disconnected(connection *Connection) {
	h.mu.Lock()
	defer h.mu.Unlock()
	connection.Online = false
	connection.LastSeen = time.Now()
}

// Seen records a sign of life and the browser's viewport.
func (h *Hub) Seen(connection *Connection, width, height int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	connection.LastSeen = time.Now()
	if width > 0 && width <= maxViewportSide && height > 0 && height <= maxViewportSide {
		connection.Width, connection.Height = width, height
	}
}

// Send delivers a message to every browser showing a display. A browser too far behind
// misses it rather than holding up the operator.
func (h *Hub) Send(id string, message Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, connection := range h.connections {
		if connection.ID == id && connection.Online {
			if message.Display != nil {
				connection.Config = *message.Display
			}
			select {
			case connection.send <- message:
			default:
			}
		}
	}
}

// Assign gives a display to the browsers matching a pairing code or connection token,
// reporting whether any matched.
func (h *Hub) Assign(code, token string, display Display) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	assigned := false
	for _, connection := range h.connections {
		matches := (code != "" && connection.Code == code) || (token != "" && connection.Token == token)
		if !connection.Online || !matches {
			continue
		}
		connection.ID = display.ID
		connection.Config = display
		select {
		case connection.send <- Message{Type: MessagePair, Display: &display}:
		default:
		}
		assigned = true
	}
	return assigned
}

// HasTarget reports whether a pairing code or token names an online browser.
func (h *Hub) HasTarget(code, token string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, connection := range h.connections {
		if connection.Online && ((code != "" && connection.Code == code) || (token != "" && connection.Token == token)) {
			return true
		}
	}
	return false
}

// ByDevice returns a copy of every connection, grouped by IP address.
func (h *Hub) ByDevice() map[string][]Connection {
	h.mu.Lock()
	defer h.mu.Unlock()
	groups := map[string][]Connection{}
	for _, connection := range h.connections {
		copied := *connection
		copied.send = nil
		groups[connection.IP] = append(groups[connection.IP], copied)
	}
	return groups
}
