// Package field holds the types shared by the match state machine and the
// Driver Station service, so neither has to import the other.
package field

import "fmt"

// Station is one of the six player stations.
type Station int

const (
	R1 Station = iota
	R2
	R3
	B1
	B2
	B3
)

// NumStations is the number of player stations on a field.
const NumStations = 6

var stationNames = [NumStations]string{"R1", "R2", "R3", "B1", "B2", "B3"}

func (s Station) String() string {
	if s < 0 || int(s) >= NumStations {
		return fmt.Sprintf("Station(%d)", int(s))
	}
	return stationNames[s]
}

// ParseStation converts a name such as "R1" to a Station.
func ParseStation(name string) (Station, error) {
	for i, stationName := range stationNames {
		if stationName == name {
			return Station(i), nil
		}
	}
	return 0, fmt.Errorf("unknown station %q", name)
}

// MaxTeamNumber is the highest number the 10.TE.AM.x address scheme can hold.
const MaxTeamNumber = 25599

// MatchType is the competition level of a match.
type MatchType string

const (
	MatchTest          MatchType = "test"
	MatchPractice      MatchType = "practice"
	MatchQualification MatchType = "qualification"
	MatchPlayoff       MatchType = "playoff"
)

// Valid reports whether t is a known match type.
func (t MatchType) Valid() bool {
	switch t {
	case MatchTest, MatchPractice, MatchQualification, MatchPlayoff:
		return true
	}
	return false
}

// Control is what one station's robot should be doing right now.
type Control struct {
	Team    int // Zero when the station is empty.
	Auto    bool
	Enabled bool
	EStop   bool
	AStop   bool
	// RefereeEStop marks an E-stop that field staff pressed, so current Driver
	// Stations can tell the team it was not their own button.
	RefereeEStop bool
}

// Frame is the complete output of the match state machine for the DS service.
type Frame struct {
	Stations         [NumStations]Control
	MatchType        MatchType
	MatchNumber      int
	SecondsRemaining int
	// ReplayNumber counts plays of this match, starting at 1.
	ReplayNumber int
	// GameData is the game-specific message for robots, empty until decided.
	GameData string
}

// DSReported is a Driver Station's own report of its robot mode, from its log
// packets. It is only meaningful when Valid.
type DSReported struct {
	Valid   bool `json:"valid"`
	Auto    bool `json:"auto"`
	Teleop  bool `json:"teleop"`
	Enabled bool `json:"enabled"`
}

// Link is the connection health reported for one station.
type Link struct {
	DSReported    DSReported `json:"dsReported"`
	DS            bool       `json:"ds"`
	Radio         bool       `json:"radio"`
	Rio           bool       `json:"rio"`
	Robot         bool       `json:"robot"`
	BatteryVolts  float64    `json:"batteryVolts"`
	TripTimeMs    int        `json:"tripTimeMs"`
	MissedPackets int        `json:"missedPackets"`
	// WrongStation names the station the team is physically plugged into when
	// that is not its assigned one. "?" means a station not in this match.
	WrongStation string `json:"wrongStation,omitempty"`
}

// ButtonSource names where a station's physical stop buttons are wired. The
// event declares it, so a source that is missing is a fault, not an absence.
type ButtonSource string

const (
	// ButtonsNone means the station has no physical buttons; Driver Station Lite
	// mode leaves teams their own stop key instead.
	ButtonsNone ButtonSource = "none"
	// ButtonsNode means the station's RK board relays a Pico button box.
	ButtonsNode ButtonSource = "node"
	// ButtonsPLC means the buttons are inputs on the field PLC.
	ButtonsPLC ButtonSource = "plc"
	// ButtonsTeamsign means the team sign at the station reads the buttons.
	ButtonsTeamsign ButtonSource = "teamsign"
)

// Valid reports whether s is a known source.
func (s ButtonSource) Valid() bool {
	return s == ButtonsNone || s == ButtonsNode || s == ButtonsPLC || s == ButtonsTeamsign
}

// StopButtons is one station's physical stop buttons as their source reports them.
type StopButtons struct {
	// Healthy means the source is reporting and the buttons themselves are wired.
	// Buttons are normally closed, so a cut wire reads as pressed, not as healthy.
	Healthy      bool `json:"healthy"`
	EStopPressed bool `json:"eStopPressed"`
	AStopPressed bool `json:"aStopPressed"`
	// EStopPresses and AStopPresses count presses since the source started. A
	// change across an outage reveals a press made while it was unhealthy. Sources
	// that cannot count, such as a PLC, leave them zero.
	EStopPresses uint32 `json:"eStopPresses"`
	AStopPresses uint32 `json:"aStopPresses"`
}

// PLCInputs is what the field PLC last reported.
type PLCInputs struct {
	// Healthy means the last poll succeeded within the deadline.
	Healthy    bool                     `json:"healthy"`
	FieldEStop bool                     `json:"fieldEStop"`
	Stations   [NumStations]StopButtons `json:"stations"`
	// Counters holds the season's named registers, such as hub ball counts.
	Counters map[string]int `json:"counters,omitempty"`
}

// StackLight is the field stack light and buzzer.
type StackLight struct {
	Red    bool `json:"red"`
	Blue   bool `json:"blue"`
	Orange bool `json:"orange"`
	Green  bool `json:"green"`
	Buzzer bool `json:"buzzer"`
}

// PLCOutputs is what the field PLC should drive. The PLC driver adds its own
// heartbeat.
type PLCOutputs struct {
	Stack           StackLight `json:"stack"`
	FieldResetLight bool       `json:"fieldResetLight"`
	// MatchReset pulses when a match loads, so field elements return home.
	MatchReset bool `json:"matchReset"`
	// Season holds the season's named coils, such as hub motors and lights.
	Season map[string]bool `json:"season,omitempty"`
}

// ServiceStatus reports whether the DS service holds its network ports.
type ServiceStatus struct {
	Ready bool   `json:"ready"`
	Error string `json:"error,omitempty"`
	// Warning describes a setup problem that does not stop the service, such as
	// the FMS host lacking the field address.
	Warning string `json:"warning,omitempty"`
}
