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

// Link is the connection health reported for one station.
type Link struct {
	DS            bool    `json:"ds"`
	Radio         bool    `json:"radio"`
	Rio           bool    `json:"rio"`
	Robot         bool    `json:"robot"`
	BatteryVolts  float64 `json:"batteryVolts"`
	TripTimeMs    int     `json:"tripTimeMs"`
	MissedPackets int     `json:"missedPackets"`
	// WrongStation names the station the team is physically plugged into when
	// that is not its assigned one. "?" means a station not in this match.
	WrongStation string `json:"wrongStation,omitempty"`
}

// ServiceStatus reports whether the DS service holds its network ports.
type ServiceStatus struct {
	Ready bool   `json:"ready"`
	Error string `json:"error,omitempty"`
}
