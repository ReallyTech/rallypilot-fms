package stationnode

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"regexp"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/field"
)

const (
	maxPendingConnections = 32
	maxPendingPerIP       = 4
	maxReportsPerSecond   = 50
	reportStaleness       = 500 * time.Millisecond
	maxLabelLength        = 100
	maxSoftwareLength     = 64
	sendBufferSize        = 16
)

var codePattern = regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}$`)

// CheckCode reports whether code is a valid pairing code.
func CheckCode(code string) bool {
	return codePattern.MatchString(code)
}

// Connection represents a pending or authenticated station connection.
type Connection struct {
	Code        string    `json:"code"`
	IP          string    `json:"ip"`
	ConnectedAt time.Time `json:"connectedAt"`
	node        Node
	send        chan Message
	reportTimes []time.Time
	hasReport   bool
}

// Messages returns outbound messages until the connection closes.
func (connection *Connection) Messages() <-chan Message {
	return connection.send
}

type buttonCache struct {
	Values [field.NumStations]field.StopButtons
	Seen   [field.NumStations]time.Time
	Online [field.NumStations]bool
}

// Hub manages station identities, connections, and button reports.
type Hub struct {
	mu          sync.Mutex
	store       *Store
	snapshot    func() *arena.Snapshot
	now         func() time.Time
	connections map[*Connection]bool
	history     map[string]Node
	cache       atomic.Pointer[buttonCache]
}

// NewHub creates a station connection hub.
func NewHub(store *Store, snapshot func() *arena.Snapshot, log *slog.Logger) *Hub {
	hub := &Hub{
		store:       store,
		snapshot:    snapshot,
		now:         time.Now,
		connections: map[*Connection]bool{},
		history:     map[string]Node{},
	}
	hub.cache.Store(&buttonCache{})
	return hub
}

// Snapshot returns the current arena snapshot.
func (hub *Hub) Snapshot() *arena.Snapshot {
	if hub.snapshot == nil {
		return nil
	}
	return hub.snapshot()
}

// Connect authenticates a node or registers a pending pairing connection.
func (hub *Hub) Connect(ctx context.Context, token, code, ip string) (*Connection, error) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	var node Node
	if token != "" {
		if code != "" {
			return nil, ErrInvalid
		}
		var err error
		node, err = hub.store.Authenticate(ctx, token)
		if err != nil {
			return nil, err
		}
	} else {
		if !CheckCode(code) {
			return nil, ErrInvalid
		}
		pending, onIP := 0, 0
		for connection := range hub.connections {
			if connection.node.ID == "" {
				pending++
				if connection.IP == ip {
					onIP++
				}
				if connection.Code == code {
					return nil, ErrInvalid
				}
			}
		}
		if pending >= maxPendingConnections || onIP >= maxPendingPerIP {
			return nil, ErrLimit
		}
	}
	connection := &Connection{
		Code: code, IP: ip, ConnectedAt: hub.now(),
		node: node, send: make(chan Message, sendBufferSize),
	}
	for existing := range hub.connections {
		if node.ID != "" && existing.node.ID == node.ID {
			hub.closeConnection(existing, "replaced")
		}
	}
	hub.connections[connection] = true
	return connection, nil
}

// publish rebuilds the immutable button cache while the hub lock is held.
func (hub *Hub) publish() {
	cache := &buttonCache{}
	previous := hub.cache.Load()
	cache.Values = previous.Values
	cache.Seen = previous.Seen
	for _, node := range hub.history {
		station, err := field.ParseStation(node.Station)
		if err != nil {
			continue
		}
		if node.LastReport != nil {
			buttons := node.LastReport.Buttons
			cache.Values[station] = field.StopButtons{
				Healthy:      buttons.Connected,
				EStopPressed: buttons.EStopPressed,
				AStopPressed: buttons.AStopPressed,
				EStopPresses: buttons.EStopPresses,
				AStopPresses: buttons.AStopPresses,
			}
			cache.Seen[station] = node.LastSeen
		}
	}
	for connection := range hub.connections {
		if station, err := field.ParseStation(connection.node.Station); err == nil {
			cache.Online[station] = true
		}
	}
	hub.cache.Store(cache)
}

// Buttons returns cached button states with stale inputs marked unhealthy.
func (hub *Hub) Buttons() [field.NumStations]field.StopButtons {
	cache := hub.cache.Load()
	values := cache.Values
	for index := range values {
		if !cache.Online[index] ||
			hub.now().Sub(cache.Seen[index]) > reportStaleness || !values[index].Healthy {
			values[index].Healthy = false
			values[index].EStopPressed = false
			values[index].AStopPressed = false
		}
	}
	return values
}

// Disconnect removes a closed connection from the hub.
func (hub *Hub) Disconnect(connection *Connection) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	delete(hub.connections, connection)
	hub.publish()
}

// closeConnection replaces queued updates with a terminal message and closes the send channel.
func (hub *Hub) closeConnection(connection *Connection, kind string) {
	delete(hub.connections, connection)
	// Terminal messages take priority over queued screen updates.
drain:
	for {
		select {
		case <-connection.send:
		default:
			break drain
		}
	}
	select {
	case connection.send <- Message{Type: kind}:
	default:
	}
	close(connection.send)
}

// Report validates and caches a hardware report.
func (hub *Hub) Report(connection *Connection, report Report) error {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if !hub.connections[connection] || connection.node.ID == "" ||
		report.Type != "report" || utf8.RuneCountInString(report.Software) > maxSoftwareLength {
		return ErrInvalid
	}
	now := hub.now()
	times := connection.reportTimes[:0]
	for _, stamp := range connection.reportTimes {
		if now.Sub(stamp) < time.Second {
			times = append(times, stamp)
		}
	}
	connection.reportTimes = append(times, now)
	if len(connection.reportTimes) > maxReportsPerSecond {
		return ErrLimit
	}
	if connection.hasReport && int32(report.Seq-connection.node.LastReport.Seq) <= 0 {
		return ErrInvalid
	}
	connection.hasReport = true
	connection.node.LastReport = &report
	connection.node.LastSeen = now
	hub.history[connection.node.ID] = connection.node
	hub.publish()
	return nil
}

// Station returns the assigned station for a connection.
func (hub *Hub) Station(connection *Connection) string {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	return connection.node.Station
}

// List returns saved nodes and pending connections.
func (hub *Hub) List(ctx context.Context) ([]Node, []Connection, error) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	nodes, err := hub.store.List(ctx)
	pending := []Connection{}
	for index, node := range nodes {
		if saved, ok := hub.history[node.ID]; ok {
			node.IP = saved.IP
			node.LastSeen = saved.LastSeen
			node.LastReport = saved.LastReport
		}
		for connection := range hub.connections {
			if connection.node.ID == node.ID {
				// A node that stays connected but stops reporting is as useless as one that left.
				heard := node.LastSeen
				if connection.ConnectedAt.After(heard) {
					heard = connection.ConnectedAt
				}
				node.Online = hub.now().Sub(heard) <= reportStaleness
				node.IP = connection.IP
			}
		}
		nodes[index] = node
	}
	for connection := range hub.connections {
		if connection.node.ID == "" {
			pending = append(pending, Connection{Code: connection.Code, IP: connection.IP, ConnectedAt: connection.ConnectedAt})
		}
	}
	return nodes, pending, err
}

// Change serializes persistence and live identity changes, preventing authentication races.
func (hub *Hub) Change(ctx context.Context, id, code, station, label string) (Node, error) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if _, err := field.ParseStation(station); err != nil || utf8.RuneCountInString(label) > maxLabelLength {
		return Node{}, ErrInvalid
	}
	var target *Connection
	var node Node
	var token string
	nodes, err := hub.store.List(ctx)
	if err != nil {
		return node, err
	}
	if id == "" {
		for connection := range hub.connections {
			if connection.node.ID == "" && connection.Code == code {
				target = connection
			}
		}
		if target == nil {
			return node, ErrUnknown
		}
		node.ID, err = randomHex(4)
		if err != nil {
			return node, err
		}
		token, err = randomHex(32)
		if err != nil {
			return node, err
		}
		hash := sha256.Sum256([]byte(token))
		node.TokenHash = hash[:]
		node.CreatedAt = hub.now().UnixMilli()
	} else {
		for _, saved := range nodes {
			if saved.ID == id {
				node = saved
			}
		}
		if node.ID == "" {
			return node, ErrUnknown
		}
	}
	node.Station = station
	node.Label = label
	if err := hub.store.Save(ctx, node); err != nil {
		return node, err
	}
	for connection := range hub.connections {
		if connection.node.ID != node.ID && connection.node.Station == station {
			hub.closeConnection(connection, "revoked")
		} else if connection.node.ID == node.ID {
			connection.node.Station = station
			connection.node.Label = label
			hub.enqueue(connection, Message{Type: "assigned", Station: station})
		}
	}
	for key, saved := range hub.history {
		if saved.Station == station || key == node.ID {
			delete(hub.history, key)
		}
	}
	if target != nil {
		target.node = node
		hub.enqueue(target, Message{Type: "paired", Token: token, NodeID: node.ID, Station: station})
	}
	hub.publish()
	return node, nil
}

// A slow screen reconnects rather than delaying an operator's request.
func (hub *Hub) enqueue(connection *Connection, message Message) {
	select {
	case connection.send <- message:
	default:
		delete(hub.connections, connection)
		close(connection.send)
	}
}

// Delete removes a node and revokes its active connections.
func (hub *Hub) Delete(ctx context.Context, id string) error {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if err := hub.store.Delete(ctx, id); err != nil {
		return err
	}
	for connection := range hub.connections {
		if connection.node.ID == id {
			hub.closeConnection(connection, "revoked")
		}
	}
	delete(hub.history, id)
	hub.publish()
	return nil
}

// Identify requests identification on an active node.
func (hub *Hub) Identify(id string) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	for connection := range hub.connections {
		if connection.node.ID == id {
			select {
			case connection.send <- Message{Type: "identify"}:
			default:
			}
		}
	}
}
