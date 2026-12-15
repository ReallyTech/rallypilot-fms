// Package agentsim is a stand-in for a team sign's agent: it pairs with a code,
// keeps its token, says hello, sends its status and records what FMS tells it.
package agentsim

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/penguin04172/rallypilot-fms/internal/teamsign"
)

// Agent is one simulated team sign. Its exported fields may be changed under Lock.
type Agent struct {
	sync.Mutex
	// FMS is the FMS base address, such as http://10.0.100.5:8080.
	FMS      string
	Code     string
	Token    string
	DeviceID string
	Hostname string
	Buttons  teamsign.Buttons
	// Sound is the match sound setting the status reports; set messages change it.
	Sound teamsign.Sound
	// NoSound leaves the sound capability out, as a sign without a speaker would.
	NoSound bool
	// StatusEvery is how often a status goes out; zero means every 2 seconds.
	StatusEvery time.Duration

	// What FMS said, newest last.
	Received []map[string]any
	Station  string
	Name     string
	// Unpaired is true once FMS removed the sign.
	Unpaired bool

	reconnect chan struct{}
}

// ErrUnpaired means FMS no longer knows the sign.
var ErrUnpaired = errors.New("unpaired")

func (a *Agent) socketURL() string {
	address := strings.Replace(strings.TrimRight(a.FMS, "/"), "http", "ws", 1) + "/api/v1/teamsigns/connect"
	a.Lock()
	defer a.Unlock()
	if a.Token == "" {
		address += "?code=" + a.Code
	}
	return address
}

// Restart drops the connection; the agent comes back with a fresh hello, as a
// restarted agent would.
func (a *Agent) Restart() {
	a.Lock()
	defer a.Unlock()
	if a.reconnect != nil {
		select {
		case a.reconnect <- struct{}{}:
		default:
		}
	}
}

// Run keeps the agent connected until ctx ends.
func (a *Agent) Run(ctx context.Context) {
	a.Lock()
	a.reconnect = make(chan struct{}, 1)
	a.Unlock()
	for ctx.Err() == nil {
		err := a.session(ctx)
		if errors.Is(err, ErrUnpaired) {
			a.Lock()
			a.Token, a.Unpaired = "", true
			a.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (a *Agent) session(ctx context.Context) error {
	header := http.Header{}
	a.Lock()
	if a.Token != "" {
		header.Set("Authorization", "Bearer "+a.Token)
	}
	every := a.StatusEvery
	reconnect := a.reconnect
	a.Unlock()
	if every == 0 {
		every = 2 * time.Second
	}
	socket, response, err := websocket.Dial(ctx, a.socketURL(), &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		if response != nil && response.StatusCode == http.StatusUnauthorized {
			return ErrUnpaired
		}
		return err
	}
	defer socket.CloseNow()
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	readErr := make(chan error, 1)
	go func() {
		for {
			var message map[string]any
			if err := wsjson.Read(sessionCtx, socket, &message); err != nil {
				if websocket.CloseStatus(err) == teamsign.CloseUnpaired {
					readErr <- ErrUnpaired
				} else {
					readErr <- err
				}
				return
			}
			a.handle(message)
		}
	}()
	a.Lock()
	capabilities := []string{"brightness", "displayPower", "identify", "forceScreen"}
	if !a.NoSound {
		capabilities = append(capabilities, teamsign.CapabilitySound)
	}
	hello := map[string]any{
		"type": "hello", "deviceId": a.DeviceID, "hostname": a.Hostname, "version": "sim",
		"ip": "127.0.0.1", "outputs": []string{"HDMI-A-1", "DSI-1"},
		"capabilities": capabilities,
	}
	a.Unlock()
	if err := wsjson.Write(sessionCtx, socket, hello); err != nil {
		return err
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	seq := 0
	for {
		seq++
		a.Lock()
		status := map[string]any{
			"type": "status", "seq": seq, "station": a.Station, "buttons": a.Buttons,
			"brightness": 30, "displayPower": map[string]bool{"HDMI-A-1": true, "DSI-1": true},
		}
		if !a.NoSound {
			status["sound"] = a.Sound
		}
		a.Unlock()
		if err := wsjson.Write(sessionCtx, socket, status); err != nil {
			return err
		}
		select {
		case err := <-readErr:
			return err
		case <-reconnect:
			socket.Close(websocket.StatusNormalClosure, "")
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (a *Agent) handle(message map[string]any) {
	a.Lock()
	defer a.Unlock()
	a.Received = append(a.Received, message)
	switch message["type"] {
	case "paired":
		a.Token, _ = message["token"].(string)
		a.Unpaired = false
	case "assign":
		a.Station, _ = message["station"].(string)
		a.Name, _ = message["name"].(string)
	case "set":
		if volume, ok := message["volume"].(float64); ok {
			a.Sound.Volume = int(volume)
		}
		if enabled, ok := message["matchSounds"].(bool); ok {
			a.Sound.Enabled = enabled
		}
	}
}

// Last returns the newest message of a type FMS sent, or nil.
func (a *Agent) Last(kind string) map[string]any {
	a.Lock()
	defer a.Unlock()
	for i := len(a.Received) - 1; i >= 0; i-- {
		if a.Received[i]["type"] == kind {
			return a.Received[i]
		}
	}
	return nil
}

// Summary describes the agent for a log line.
func (a *Agent) Summary() string {
	a.Lock()
	defer a.Unlock()
	text, _ := json.Marshal(map[string]any{"station": a.Station, "name": a.Name, "paired": a.Token != "", "unpaired": a.Unpaired})
	return string(text)
}
