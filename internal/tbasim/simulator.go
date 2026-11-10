// Package tbasim is an in-process stand-in for The Blue Alliance: the read API for
// team details and the trusted write API, with the same signature check.
package tbasim

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options are the event code and credentials the simulator accepts.
type Options struct {
	EventCode  string
	AuthID     string
	AuthSecret string
	ReadKey    string
}

// TeamRecord is one team the read API serves.
type TeamRecord struct {
	Number     int
	Nickname   string
	Name       string
	SchoolName string
	City       string
	StateProv  string
	Country    string
	RookieYear int
	RobotName  string
	RobotYear  int
	AvatarPNG  []byte
}

// Simulator records what was published and serves the teams it was given.
type Simulator struct {
	mutex   sync.Mutex
	options Options
	teams   map[int]TeamRecord
	calls   []string
	bodies  map[string]json.RawMessage
	// failureStatus makes the next request fail, once.
	down          bool
	latency       time.Duration
	failureStatus int
}

// maxRequestBytes bounds a write request body.
const maxRequestBytes = 4 << 20

// New returns an empty simulator.
func New(options Options) *Simulator {
	return &Simulator{options: options, teams: map[int]TeamRecord{}, bodies: map[string]json.RawMessage{}}
}

// AddTeam makes a team available on the read API.
func (simulator *Simulator) AddTeam(team TeamRecord) {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	team.AvatarPNG = bytes.Clone(team.AvatarPNG)
	simulator.teams[team.Number] = team
}

// Calls lists accepted writes in order, such as "matches/update".
func (simulator *Simulator) Calls() []string {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	return append([]string{}, simulator.calls...)
}

// Body returns the last body accepted for a write such as "matches/update".
func (simulator *Simulator) Body(action string) json.RawMessage {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	return bytes.Clone(simulator.bodies[action])
}

// SetFailure makes the next request fail with status; 0 clears it.
func (simulator *Simulator) SetFailure(status int) {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	simulator.failureStatus = status
}

// SamplePNG is a valid one-pixel PNG for tests.
func SamplePNG() []byte {
	var buffer bytes.Buffer
	_ = png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	return buffer.Bytes()
}

// ServeHTTP answers trusted writes and read requests.
func (simulator *Simulator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	simulator.mutex.Lock()
	down, latency := simulator.down, simulator.latency
	simulator.mutex.Unlock()
	if latency > 0 {
		timer := time.NewTimer(latency)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return
		}
	}
	if down {
		http.Error(w, "simulator down", http.StatusServiceUnavailable)
		return
	}

	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	if simulator.failureStatus != 0 {
		status := simulator.failureStatus
		simulator.failureStatus = 0
		http.Error(w, "simulated failure", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	respond := func(value any) { _ = json.NewEncoder(w).Encode(value) }
	trustedWrite := len(parts) == 7 && strings.Join(parts[:4], "/") == "api/trusted/v1/event"
	if trustedWrite && r.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBytes))
		signature := md5.Sum(append([]byte(simulator.options.AuthSecret+r.URL.Path), body...))
		signed := r.Header.Get("X-TBA-Auth-Sig") == fmt.Sprintf("%x", signature)
		knownEvent := parts[4] == simulator.options.EventCode
		if err != nil || !knownEvent || r.Header.Get("X-TBA-Auth-Id") != simulator.options.AuthID || !signed {
			http.Error(w, "unauthorized", 401)
			return
		}
		if !json.Valid(body) {
			http.Error(w, "invalid JSON", 400)
			return
		}
		action := parts[5] + "/" + parts[6]
		simulator.calls = append(simulator.calls, action)
		simulator.bodies[action] = bytes.Clone(body)
		respond(map[string]bool{"ok": true})
		return
	}
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v3" && r.Method == "GET" {
		if r.Header.Get("X-TBA-Auth-Key") != simulator.options.ReadKey {
			http.Error(w, "unauthorized", 401)
			return
		}
		if parts[2] == "event" && len(parts) == 4 && parts[3] == simulator.options.EventCode {
			respond(map[string]string{"key": parts[3], "name": "TBA Simulator"})
			return
		}
		if parts[2] == "team" {
			number, _ := strconv.Atoi(strings.TrimPrefix(parts[3], "frc"))
			team, ok := simulator.teams[number]
			if !ok {
				http.NotFound(w, r)
				return
			}
			if len(parts) == 4 {
				respond(map[string]any{
					"team_number": number,
					"nickname":    team.Nickname,
					"name":        team.Name,
					"school_name": team.SchoolName,
					"city":        team.City,
					"state_prov":  team.StateProv,
					"country":     team.Country,
					"rookie_year": team.RookieYear,
				})
				return
			}
			if len(parts) == 5 && parts[4] == "robots" {
				respond([]any{map[string]any{"year": team.RobotYear, "robot_name": team.RobotName}})
				return
			}
			if len(parts) == 6 && parts[4] == "media" {
				media := []any{}
				if len(team.AvatarPNG) > 0 {
					encoded := base64.StdEncoding.EncodeToString(team.AvatarPNG)
					media = append(media, map[string]any{
						"type":    "avatar",
						"details": map[string]string{"base64Image": encoded},
					})
				}
				respond(media)
				return
			}
		}
	}
	http.NotFound(w, r)
}
