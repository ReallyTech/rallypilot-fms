package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/telemetry"
)

// matchLogRoles may read match logs: the FTA diagnoses robots with them and the
// scorekeeper checks them between matches. Administrators always may.
var matchLogRoles = []auth.Role{auth.RoleFTA, auth.RoleScorekeeper}

// testMatchKeyPrefix starts the keys the flow gives test matches.
const testMatchKeyPrefix = "test-"

func (s *Server) routeMatchLogs(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/match-logs", s.requireRole(s.handleMatchLogs, matchLogRoles...))
	mux.HandleFunc("GET /api/v1/match-logs/{key}/{play}", s.requireRole(s.handleMatchLog, matchLogRoles...))
	mux.HandleFunc("GET /api/v1/team-logs/{team}", s.requireRole(s.handleTeamLogs, matchLogRoles...))
}

// labeledRecording adds the match's display name to a recording.
type labeledRecording struct {
	telemetry.Recording
	Label string `json:"label"`
}

// matchLabels maps match keys to display names. Test matches are not
// scheduled, so they get a fixed name.
func (s *Server) matchLabels(r *http.Request) (func(key string) string, error) {
	matches, err := s.Events.Matches(r.Context(), "")
	if err != nil {
		return nil, err
	}
	labels := make(map[string]string, len(matches))
	for _, match := range matches {
		labels[match.Key] = match.Label
	}
	return func(key string) string {
		if label, ok := labels[key]; ok {
			return label
		}
		if strings.HasPrefix(key, testMatchKeyPrefix) {
			return "Test"
		}
		return key
	}, nil
}

func (s *Server) handleMatchLogs(w http.ResponseWriter, r *http.Request, _ auth.User) {
	recordings, err := s.Telemetry.Recordings(r.Context())
	if err != nil {
		s.internalError(w, "list match logs", err)
		return
	}
	labelFor, err := s.matchLabels(r)
	if err != nil {
		s.internalError(w, "list matches", err)
		return
	}
	labeled := make([]labeledRecording, len(recordings))
	for index, recording := range recordings {
		labeled[index] = labeledRecording{Recording: recording, Label: labelFor(recording.Key)}
	}
	writeJSON(w, http.StatusOK, map[string]any{"recordings": labeled})
}

func (s *Server) handleMatchLog(w http.ResponseWriter, r *http.Request, _ auth.User) {
	play, err := strconv.Atoi(r.PathValue("play"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("match.invalid_key"))
		return
	}
	log, err := s.Telemetry.Play(r.Context(), telemetry.MatchRef{Key: r.PathValue("key"), PlayNumber: play})
	if errors.Is(err, telemetry.ErrNoData) {
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("match.no_log"))
		return
	}
	if err != nil {
		s.internalError(w, "read match log", err)
		return
	}
	labelFor, err := s.matchLabels(r)
	if err != nil {
		s.internalError(w, "list matches", err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		telemetry.PlayLog
		Label string `json:"label"`
	}{log, labelFor(log.Key)})
}

func (s *Server) handleTeamLogs(w http.ResponseWriter, r *http.Request, _ auth.User) {
	team, err := strconv.Atoi(r.PathValue("team"))
	if err != nil || team <= 0 {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("team.invalid_number"))
		return
	}
	plays, err := s.Telemetry.TeamPlays(r.Context(), team)
	if err != nil {
		s.internalError(w, "read team logs", err)
		return
	}
	labelFor, err := s.matchLabels(r)
	if err != nil {
		s.internalError(w, "list matches", err)
		return
	}
	type labeledPlay struct {
		telemetry.TeamPlay
		Label string `json:"label"`
	}
	labeled := make([]labeledPlay, len(plays))
	for index, play := range plays {
		labeled[index] = labeledPlay{TeamPlay: play, Label: labelFor(play.Key)}
	}
	writeJSON(w, http.StatusOK, map[string]any{"team": team, "plays": labeled})
}
