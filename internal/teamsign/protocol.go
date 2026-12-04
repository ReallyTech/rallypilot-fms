package teamsign

import (
	"encoding/json"
	"strings"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// CloseUnpaired is the WebSocket close code FMS sends after unpairing a sign,
// so its agent can tell being removed from losing the network.
const CloseUnpaired = 4401

// ReadLimit bounds one message from an agent.
const ReadLimit = 16 << 10

// codeAlphabet leaves out 0, O, 1 and I, which are misread across a room.
const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

const codeLength = 4

// Screens a sign can be held on by hand; empty follows FMS.
var forcedScreens = []string{"standby", "blank", "logo", "field_reset", "volunteers", "break"}

// Hello is the first message an agent sends on every connection.
type Hello struct {
	DeviceID     string   `json:"deviceId"`
	Hostname     string   `json:"hostname"`
	Version      string   `json:"version"`
	IP           string   `json:"ip"`
	Outputs      []string `json:"outputs"`
	Capabilities []string `json:"capabilities"`
}

// Buttons are the board's stop inputs, as station nodes report them. The press
// counts come from the agent, which starts them at zero when it restarts.
type Buttons struct {
	Connected    bool   `json:"connected"`
	EStopPressed bool   `json:"eStopPressed"`
	AStopPressed bool   `json:"aStopPressed"`
	EStopPresses uint32 `json:"eStopPresses"`
	AStopPresses uint32 `json:"aStopPresses"`
}

// CapabilitySound is the capability of a sign that plays the match sounds.
const CapabilitySound = "sound"

// TestSounds are the match sounds a sign can be asked to play at once.
var TestSounds = []string{"auto", "teleop", "endgame", "matchEnd", "abort"}

// Sound is a sign's match sound setting, which each status carries as "sound"
// when the sign has the sound capability. The console reads it from the status.
type Sound struct {
	Enabled bool `json:"enabled"`
	// Volume is 0 to 100.
	Volume int `json:"volume"`
}

// incoming is any agent message; Status keeps the whole message for the console.
type incoming struct {
	Type    string   `json:"type"`
	Seq     uint32   `json:"seq"`
	Buttons *Buttons `json:"buttons"`
}

// NormalizeCode upper-cases a pairing code and checks its characters.
func NormalizeCode(code string) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != codeLength {
		return "", messages.Wrap(event.ErrInvalid, "teamsign.invalid_code")
	}
	for _, character := range code {
		if !strings.ContainsRune(codeAlphabet, character) {
			return "", messages.Wrap(event.ErrInvalid, "teamsign.invalid_code")
		}
	}
	return code, nil
}

// decodeHello requires the identity fields the console shows.
func decodeHello(data []byte) (Hello, error) {
	var hello Hello
	if err := json.Unmarshal(data, &hello); err != nil || hello.DeviceID == "" {
		return Hello{}, messages.Wrap(event.ErrInvalid, "teamsign.bad_message")
	}
	return hello, nil
}

func hasCapability(hello *Hello, name string) bool {
	if hello == nil {
		return false
	}
	for _, capability := range hello.Capabilities {
		if capability == name {
			return true
		}
	}
	return false
}
