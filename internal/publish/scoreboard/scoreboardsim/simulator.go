// Package scoreboardsim is an in-process Scoreboard site for tests and manual runs.
// It checks signatures and the upload rules that matter to FMS, not the whole schema.
package scoreboardsim

import (
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/publish"
	"github.com/penguin04172/rallypilot-fms/internal/publish/scoreboard"
)

// maxClockSkew is how far a request timestamp may be from the simulator's clock.
const maxClockSkew = 300

// Options configure a Simulator. SeasonID defaults to frc2026 and SeasonKind to official.
type Options struct {
	EventKey   string
	KeyID      string
	Secret     string
	SeasonID   string
	SeasonKind string
	Now        func() time.Time
}

// Simulator is one event on a fake Scoreboard site.
type Simulator struct {
	mutex    sync.Mutex
	options  Options
	revision int64
	content  json.RawMessage
	syncs    int
	// failureStatus and failureCode make the next request fail, once.
	down          bool
	latency       time.Duration
	failureStatus int
	failureCode   string
	archived      bool
	lastSync      string
	playoffType   *string
}

func New(options Options) *Simulator {
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.SeasonID == "" {
		options.SeasonID = "frc2026"
	}
	if options.SeasonKind == "" {
		options.SeasonKind = "official"
	}
	return &Simulator{options: options}
}

// Latest returns the last accepted upload, if any.
func (simulator *Simulator) Latest() (int64, json.RawMessage, bool) {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	return simulator.revision, append(json.RawMessage(nil), simulator.content...), simulator.content != nil
}

// Syncs counts accepted uploads, not counting dry runs.
func (simulator *Simulator) Syncs() int {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	return simulator.syncs
}

// SetFailure makes the next request fail with status and code; 0 clears it.
func (simulator *Simulator) SetFailure(status int, code string) {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	simulator.failureStatus, simulator.failureCode = status, code
}

// SetArchived makes every request answer 423, as for an archived event.
func (simulator *Simulator) SetArchived(archived bool) {
	simulator.mutex.Lock()
	defer simulator.mutex.Unlock()
	simulator.archived = archived
}

func (simulator *Simulator) status() scoreboard.Status {
	var status scoreboard.Status
	status.Revision = simulator.revision
	status.Season.ID = simulator.options.SeasonID
	status.Season.Kind = simulator.options.SeasonKind
	status.Season.Version = 1
	status.Season.Name = simulator.options.SeasonID
	status.EventStatus = "published"
	if simulator.revision == 0 {
		status.EventStatus = "draft"
	}
	if simulator.archived {
		status.EventStatus = "archived"
	}
	status.LastSyncAt = simulator.lastSync
	status.PlayoffType = simulator.playoffType
	return status
}

type validationError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ServeHTTP answers the status and sync endpoints.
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
	revision := int64(0)
	reject := func(status int, code string, errors []validationError) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		body := map[string]any{"type": "https://scoreboard.invalid/problems/" + code, "title": code, "status": status}
		if status == 409 {
			body["current"] = simulator.status()
		}
		if errors != nil {
			body["errors"] = errors
		}
		_ = json.NewEncoder(w).Encode(body)
		if r.Method == "POST" {
			slog.Info("Scoreboard sync rejected", "revision", revision, "code", code)
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, scoreboard.MaxBodySize+1))
	if err != nil {
		reject(400, "invalid-json", nil)
		return
	}
	if len(body) > scoreboard.MaxBodySize {
		reject(413, "body-too-large", nil)
		return
	}
	timestamp := r.Header.Get("X-Scoreboard-Timestamp")
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	skew := simulator.options.Now().Unix() - seconds
	expected := scoreboard.Signature(simulator.options.Secret, r.Method, r.URL.RequestURI(), timestamp, body)
	signed := hmac.Equal([]byte(expected), []byte(r.Header.Get("X-Scoreboard-Signature")))
	freshTimestamp := err == nil && skew <= maxClockSkew && skew >= -maxClockSkew
	if !freshTimestamp || !signed || r.Header.Get("X-Scoreboard-Key-Id") != simulator.options.KeyID {
		reject(401, "unauthorized", nil)
		return
	}
	prefix := "/api/fms/v1/events/" + simulator.options.EventKey
	if r.URL.Path != prefix+"/sync" && r.URL.Path != prefix+"/status" {
		reject(404, "event-not-found", nil)
		return
	}
	if simulator.failureStatus != 0 {
		status, code := simulator.failureStatus, simulator.failureCode
		simulator.failureStatus = 0
		reject(status, code, nil)
		return
	}
	if simulator.archived {
		reject(423, "event-archived", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == prefix+"/status" && r.Method == "GET" {
		_ = json.NewEncoder(w).Encode(simulator.status())
		return
	}
	if r.URL.Path != prefix+"/sync" || r.Method != "POST" {
		reject(404, "event-not-found", nil)
		return
	}
	var document struct {
		SpecVersion int    `json:"specVersion"`
		Revision    int64  `json:"revision"`
		Mode        string `json:"mode"`
		publish.Content
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &document) != nil || json.Unmarshal(body, &fields) != nil || fields == nil {
		reject(400, "invalid-json", nil)
		return
	}
	revision = document.Revision
	errors := []validationError{}
	add := func(path, message string) { errors = append(errors, validationError{path, message}) }
	if document.SpecVersion != 1 {
		add("specVersion", "must be 1")
	}
	if revision <= 0 {
		add("revision", "must be a positive integer")
	}
	if document.Mode != "full" && document.Mode != "partial" {
		add("mode", "must be full or partial")
	}
	sections := []string{"playoffType", "teams", "matches", "rankings", "alliances", "awards"}
	if document.Mode == "full" {
		for _, section := range sections {
			if _, ok := fields[section]; !ok {
				add(section, "must be a complete section")
			}
		}
	}
	content := document.Content
	if document.Mode == "partial" && simulator.content != nil {
		var previous map[string]json.RawMessage
		_ = json.Unmarshal(simulator.content, &previous)
		for _, section := range sections {
			if _, ok := fields[section]; !ok {
				fields[section] = previous[section]
			}
		}
		merged, _ := json.Marshal(fields)
		_ = json.Unmarshal(merged, &content)
	}
	teams := map[int]bool{}
	for _, team := range content.Teams {
		teams[team.Number] = true
	}
	checkTeam := func(path string, number int) {
		if !teams[number] {
			add(path, "team must be listed in teams")
		}
	}
	matchPattern := regexp.MustCompile(`^(qm[1-9][0-9]*|(ef|qf|sf|f)[1-9][0-9]*m[1-9][0-9]*)$`)
	warnings := []scoreboard.Warning{}
	for index, match := range content.Matches {
		path := fmt.Sprintf("matches[%d]", index)
		if !matchPattern.MatchString(match.Key) {
			add(path+".key", "match key is not valid")
		}
		for side, alliance := range map[string]publish.MatchAlliance{"red": match.Alliances.Red, "blue": match.Alliances.Blue} {
			for teamIndex, number := range alliance.Teams {
				checkTeam(fmt.Sprintf("%s.alliances.%s.teams[%d]", path, side, teamIndex), number)
			}
			if match.Status == "scheduled" && alliance.Score != nil {
				add(path+".alliances."+side+".score", "an unfinished match cannot have a score")
			}
			if match.Status == "completed" {
				if alliance.Score == nil {
					add(path+".alliances."+side+".score", "score is required")
				} else if match.ScoreBreakdown != nil {
					breakdown := match.ScoreBreakdown.Red
					if side == "blue" {
						breakdown = match.ScoreBreakdown.Blue
					}
					total, ok := breakdown["totalPoints"].(float64)
					if !ok || total != float64(*alliance.Score) {
						add(path+".scoreBreakdown."+side+".totalPoints", "must equal the score")
					}
				}
			}
		}
		if match.Status == "completed" {
			if match.Winner != "red" && match.Winner != "blue" && match.Winner != "tie" {
				add(path+".winner", "winner is required")
			}
			if match.ScoreBreakdown == nil {
				add(path+".scoreBreakdown", "score breakdown is required")
			}
			if match.Alliances.Red.Score != nil && match.Alliances.Blue.Score != nil {
				red, blue := *match.Alliances.Red.Score, *match.Alliances.Blue.Score
				if match.Winner == "tie" && red != blue {
					add(path+".winner", "a tie needs equal scores")
				}
				if (match.Winner == "red" && red < blue) || (match.Winner == "blue" && blue < red) {
					warnings = append(warnings, scoreboard.Warning{Code: "winner-below-score", Key: match.Key})
				}
			}
		} else if match.Status == "scheduled" {
			if match.Winner != "" {
				add(path+".winner", "an unfinished match cannot have a winner")
			}
			if match.ScoreBreakdown != nil {
				add(path+".scoreBreakdown", "an unfinished match cannot have a breakdown")
			}
		} else {
			add(path+".status", "match status is not valid")
		}
	}
	for index, ranking := range content.Rankings {
		path := fmt.Sprintf("rankings[%d]", index)
		checkTeam(path+".team", ranking.Team)
		if simulator.options.SeasonID == "frc2026" {
			valid := len(ranking.Values) == 3
			for _, key := range []string{"average_match_points", "average_auto_fuel", "average_tower"} {
				if _, ok := ranking.Values[key]; !ok {
					valid = false
				}
			}
			if !valid {
				add(path+".values", "fields must match the season's ranking definition")
			}
		}
	}
	for index, alliance := range content.Alliances {
		for pick, number := range alliance.Picks {
			checkTeam(fmt.Sprintf("alliances[%d].picks[%d]", index, pick), number)
		}
		if alliance.Backup != 0 {
			checkTeam(fmt.Sprintf("alliances[%d].backup", index), alliance.Backup)
		}
	}
	awardPattern := regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	for index, award := range content.Awards {
		path := fmt.Sprintf("awards[%d]", index)
		if !awardPattern.MatchString(award.Key) {
			add(path+".key", "award key is not valid")
		}
		if award.Team != 0 {
			checkTeam(path+".team", award.Team)
		}
	}
	if len(errors) > 0 {
		reject(422, "validation-failed", errors)
		return
	}
	if revision <= simulator.revision {
		reject(409, "stale-revision", nil)
		return
	}
	dryRun := r.URL.Query().Get("dryRun") == "true"
	changed := []string{}
	for _, section := range sections {
		if _, ok := fields[section]; ok {
			changed = append(changed, section)
		}
	}
	if !dryRun {
		simulator.revision = revision
		simulator.content, _ = json.Marshal(content)
		simulator.syncs++
		simulator.lastSync = simulator.options.Now().UTC().Format(time.RFC3339)
		simulator.playoffType = content.PlayoffType
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"applied": !dryRun, "dryRun": dryRun, "revision": revision, "changed": changed, "warnings": warnings})
	slog.Info("Scoreboard sync accepted", "revision", revision, "changed", changed, "warnings", warnings)
}
