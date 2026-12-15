package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/allianceselect"
	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/flow"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/schedule"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/games"
	"github.com/penguin04172/rallypilot-fms/internal/telemetry"
)

const maxScheduleBytes = 1 << 20

// TelemetryReader is the part of telemetry the API serves.
type TelemetryReader interface {
	WriteCSV(ctx context.Context, w io.Writer, m telemetry.MatchRef) error
	WriteScoreCSV(ctx context.Context, w io.Writer, m telemetry.MatchRef) error
	Recordings(ctx context.Context) ([]telemetry.Recording, error)
	Play(ctx context.Context, m telemetry.MatchRef) (telemetry.PlayLog, error)
	TeamPlays(ctx context.Context, team int) ([]telemetry.TeamPlay, error)
}

func (s *Server) routeMatches(mux *http.ServeMux) {
	// Public reads. None of these hold secrets.
	mux.HandleFunc("GET /api/v1/event", s.handleGetSettings)
	mux.HandleFunc("GET /api/v1/teams", s.handleListTeams)
	mux.HandleFunc("GET /api/v1/matches", s.handleListMatches)
	mux.HandleFunc("GET /api/v1/rankings", s.handleRankings)
	mux.HandleFunc("GET /api/v1/alliances", s.handleListAlliances)
	mux.HandleFunc("GET /api/v1/playoffs", s.handlePlayoffs)
	mux.HandleFunc("GET /api/v1/match/state", s.handleMatchState)
	mux.HandleFunc("GET /api/v1/seasons", s.handleListSeasons)
	mux.HandleFunc("GET /api/v1/presentation", s.handleGetPresentation)

	// Event setup.
	mux.HandleFunc("PUT /api/v1/event", s.requireRole(s.handleSaveSettings, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/event/season", s.requireRole(s.handleSelectSeason, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/teams", s.requireRole(s.handleSaveTeams, auth.RoleAdmin))
	mux.HandleFunc("DELETE /api/v1/teams/{number}", s.requireRole(s.handleDeleteTeam, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/schedule/generate", s.requireRole(s.handleGenerateSchedule, auth.RoleAdmin))
	mux.HandleFunc("POST /api/v1/schedule/import", s.requireRole(s.handleImportSchedule, auth.RoleAdmin))
	mux.HandleFunc("PUT /api/v1/alliances", s.requireRole(s.handleSaveAlliances, auth.RoleAdmin, auth.RoleScorekeeper))
	mux.HandleFunc("GET /api/v1/playoffs/plan", s.requireRole(s.handlePlanPlayoffs, auth.RoleAdmin, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/playoffs/generate", s.requireRole(s.handleGeneratePlayoffs, auth.RoleAdmin, auth.RoleScorekeeper))
	s.routeAwards(mux)

	// What the audience sees.
	mux.HandleFunc("PUT /api/v1/presentation", s.requireRole(s.handleSetPresentation, auth.RoleFTA, auth.RoleScorekeeper))

	// Running a match.
	mux.HandleFunc("POST /api/v1/match/load", s.requireRole(s.handleLoadMatch, auth.RoleFTA, auth.RoleScorekeeper))
	// Which commands each role may send is decided per command by scoreCommandRoles.
	mux.HandleFunc("POST /api/v1/match/score", s.requireRole(s.handleScoreCommand,
		auth.RoleReferee, auth.RoleHeadRef, auth.RoleScorekeeper, auth.RoleFTA, auth.RoleScorer))
	mux.HandleFunc("POST /api/v1/match/confirm", s.requireRole(s.handleConfirm, auth.RoleHeadRef))
	mux.HandleFunc("POST /api/v1/match/unconfirm", s.requireRole(s.handleUnconfirm, auth.RoleHeadRef))
	mux.HandleFunc("GET /api/v1/match/scoring-panel", s.requireRole(s.handleScoringPanel,
		auth.RoleScorer, auth.RoleHeadRef, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/match/commit", s.requireRole(s.handleCommit, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/match/post", s.requireRole(s.handlePost, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/match/discard", s.requireRole(s.handleDiscard, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/matches/{key}/edit", s.requireRole(s.handleEditResult, auth.RoleScorekeeper))
	mux.HandleFunc("POST /api/v1/matches/{key}/edit/score", s.requireRole(s.handleCorrectScore, auth.RoleScorekeeper))
	mux.HandleFunc("GET /api/v1/matches/{key}/result", s.handleOfficialResult)
	mux.HandleFunc("GET /api/v1/matches/{key}/edits", s.handleEdits)

	// Telemetry shows team connection details, so it is limited to field staff.
	mux.HandleFunc("GET /api/v1/telemetry/{key}/{play}", s.requireRole(s.handleTelemetry, matchLogRoles...))
	s.routeMatchLogs(mux)
}

// writeDomainError maps errors from the event packages to HTTP.
func (s *Server) writeDomainError(w http.ResponseWriter, operation string, err error) {
	var blockedErr *arena.BlockedError
	switch {
	case errors.As(err, &blockedErr):
		writeBlocked(w, blockedErr)
	case errors.Is(err, event.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("data.not_found"))
	case errors.Is(err, event.ErrConflict):
		writeErrorProblem(w, http.StatusConflict, "conflict", err)
	case errors.Is(err, event.ErrBackupConfirmation):
		writeErrorProblem(w, http.StatusConflict, "backup-confirmation", err)
	case errors.Is(err, allianceselect.ErrInvalid), errors.Is(err, event.ErrInvalid),
		errors.Is(err, scoring.ErrInvalid), errors.Is(err, arena.ErrInvalid):
		writeErrorProblem(w, http.StatusUnprocessableEntity, "invalid", err)
	case errors.Is(err, presentation.ErrInvalid):
		writeErrorProblem(w, http.StatusUnprocessableEntity, "invalid", err)
	case errors.Is(err, scoring.ErrClosed):
		writeProblem(w, http.StatusConflict, "conflict", messages.New("score.closed"))
	case errors.Is(err, scoring.ErrConfirmed):
		writeProblem(w, http.StatusConflict, "confirmed", messages.New("score.confirmed"))
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("request.interrupted"))
	default:
		s.internalError(w, operation, err)
	}
}

// domainErrors are the kinds whose name prefixes a message. The kind sets the HTTP
// status, and only the rest is meant for the person at the screen.
var domainErrors = []error{
	event.ErrConflict, event.ErrInvalid, event.ErrBackupConfirmation,
	scoring.ErrInvalid, arena.ErrInvalid, allianceselect.ErrInvalid,
}

func operatorMessage(err error) string {
	message := err.Error()
	for _, kind := range domainErrors {
		if rest, found := strings.CutPrefix(message, kind.Error()+": "); found {
			return rest
		}
	}
	return message
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.Events.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "get settings", err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body event.Settings
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Events.SaveSettings(r.Context(), body); err != nil {
		s.writeDomainError(w, "save settings", err)
		return
	}
	s.audit(r, user.Username, "event.settings", "")
	s.handleGetSettings(w, r)
}

// seasonListing describes a game for the settings page.
type seasonListing struct {
	Info           season.Info     `json:"info"`
	DefaultOptions json.RawMessage `json:"defaultOptions"`
	HasRuleModule  bool            `json:"hasRuleModule"`
	// Rules are what a referee picks a foul's rule from, with the rule module.
	Rules  []season.Rule     `json:"rules,omitempty"`
	Phases []seasonPhaseInfo `json:"phases"`
}

type seasonPhaseInfo struct {
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	DefaultSeconds int    `json:"defaultSeconds"`
	// Required says the game cannot be scored with this phase skipped.
	Required bool `json:"required"`
}

func (s *Server) handleListSeasons(w http.ResponseWriter, _ *http.Request) {
	listings := []seasonListing{}
	for _, game := range games.All() {
		phases := []seasonPhaseInfo{}
		timeline := game.DefaultTimeline()
		for index, phase := range timeline {
			skipped := slices.Clone(timeline)
			skipped[index].Duration = 0
			phases = append(phases, seasonPhaseInfo{
				Name: phase.Name, Kind: string(phase.Kind), DefaultSeconds: int(phase.Duration.Seconds()),
				Required: game.CheckTimeline(skipped) != nil,
			})
		}
		listing := seasonListing{Info: game.Info(), DefaultOptions: game.DefaultOptions(), Phases: phases}
		if module, ok := game.(season.RuleModule); ok {
			listing.HasRuleModule, listing.Rules = true, module.Rules()
		}
		listings = append(listings, listing)
	}
	writeJSON(w, http.StatusOK, map[string]any{"seasons": listings})
}

func (s *Server) handleSelectSeason(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		ID string `json:"id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	settings, err := s.Events.SelectSeason(r.Context(), body.ID)
	if err != nil {
		s.writeDomainError(w, "select season", err)
		return
	}
	s.audit(r, user.Username, "event.season", body.ID)
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleGetPresentation(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Presentation.State())
}

func (s *Server) handleSetPresentation(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Audience   presentation.Mode        `json:"audience,omitempty"`
		Message    *presentation.Message    `json:"message,omitempty"`
		LowerThird *presentation.LowerThird `json:"lowerThird,omitempty"`
		Station    presentation.StationMode `json:"station,omitempty"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Message != nil {
		s.Presentation.SetMessage(*body.Message)
	}
	if body.LowerThird != nil {
		s.Presentation.SetLowerThird(*body.LowerThird)
	}
	if body.Audience != "" {
		if err := s.Presentation.SetAudience(body.Audience); err != nil {
			s.writeDomainError(w, "set presentation", err)
			return
		}
	}
	if body.Station != "" {
		if err := s.Presentation.SetStation(body.Station); err != nil {
			s.writeDomainError(w, "set station screens", err)
			return
		}
	}
	s.audit(r, user.Username, "presentation.set", string(body.Audience)+string(body.Station))
	writeJSON(w, http.StatusOK, s.Presentation.State())
}

func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) {
	teams, err := s.Events.Teams(r.Context())
	if err != nil {
		s.writeDomainError(w, "list teams", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"teams": teams})
}

func (s *Server) handleSaveTeams(w http.ResponseWriter, r *http.Request, user auth.User) {
	// A team may carry its WPA key, which is never part of the public team record.
	type teamWithKey struct {
		event.Team
		WPAKey string `json:"wpaKey,omitempty"`
	}
	var body struct {
		Teams []teamWithKey `json:"teams"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	teams := make([]event.Team, len(body.Teams))
	wpaKeys := map[int]string{}
	for i, item := range body.Teams {
		teams[i] = item.Team
		if item.WPAKey != "" {
			wpaKeys[item.Number] = item.WPAKey
		}
	}
	if err := s.Events.SaveTeamsWithKeys(r.Context(), teams, wpaKeys); err != nil {
		s.writeDomainError(w, "save teams", err)
		return
	}
	s.audit(r, user.Username, "event.teams", fmt.Sprintf("%d teams", len(body.Teams)))
	s.handleListTeams(w, r)
}

func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request, user auth.User) {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("team.invalid_number"))
		return
	}
	if err := s.Events.DeleteTeam(r.Context(), number); err != nil {
		s.writeDomainError(w, "delete team", err)
		return
	}
	s.audit(r, user.Username, "event.team_deleted", strconv.Itoa(number))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListMatches(w http.ResponseWriter, r *http.Request) {
	matches, err := s.Events.PublicMatches(r.Context(), field.MatchType(r.URL.Query().Get("type")))
	if err != nil {
		s.writeDomainError(w, "list matches", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

func (s *Server) handleGenerateSchedule(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body event.ScheduleRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	matches, err := s.Events.GenerateSchedule(r.Context(), body)
	if err != nil {
		s.writeDomainError(w, "generate schedule", err)
		return
	}
	s.audit(r, user.Username, "event.schedule_generated", fmt.Sprintf("%s: %d matches", body.Type, len(matches)))
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

// handleImportSchedule stores a schedule made elsewhere. The body is CSV in the
// format of schedule.WriteCSV; the query gives its type and matches per team.
func (s *Server) handleImportSchedule(w http.ResponseWriter, r *http.Request, user auth.User) {
	matchType := field.MatchType(r.URL.Query().Get("type"))
	perTeam, err := strconv.Atoi(r.URL.Query().Get("matchesPerTeam"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("schedule.invalid_per_team"))
		return
	}
	imported, err := schedule.ReadCSV(http.MaxBytesReader(w, r.Body, maxScheduleBytes))
	if err != nil {
		writeErrorProblem(w, http.StatusUnprocessableEntity, "invalid", err)
		return
	}
	matches, err := s.Events.ImportSchedule(r.Context(), matchType, perTeam, imported, nil)
	if err != nil {
		s.writeDomainError(w, "import schedule", err)
		return
	}
	s.audit(r, user.Username, "event.schedule_imported", fmt.Sprintf("%s: %d matches", matchType, len(matches)))
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

func (s *Server) handleRankings(w http.ResponseWriter, r *http.Request) {
	rankings, err := s.Results.Rankings(r.Context())
	if err != nil {
		s.writeDomainError(w, "rankings", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rankings": rankings})
}

func (s *Server) handleListAlliances(w http.ResponseWriter, r *http.Request) {
	alliances, err := s.Events.Alliances(r.Context())
	if err != nil {
		s.writeDomainError(w, "list alliances", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"alliances": alliances})
}

func (s *Server) handleSaveAlliances(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Alliances []event.Alliance `json:"alliances"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Results.SaveAlliances(r.Context(), body.Alliances); err != nil {
		s.writeDomainError(w, "save alliances", err)
		return
	}
	s.audit(r, user.Username, "event.alliances", fmt.Sprintf("%d alliances", len(body.Alliances)))
	s.handleListAlliances(w, r)
}

func (s *Server) handlePlayoffs(w http.ResponseWriter, r *http.Request) {
	playoffs, err := s.Results.Playoffs(r.Context())
	if err != nil {
		s.writeDomainError(w, "playoffs", err)
		return
	}
	if playoffs == nil {
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("playoff.no_bracket"))
		return
	}
	writeJSON(w, http.StatusOK, playoffs)
}

// handlePlanPlayoffs lists the matches and suggested breaks of the bracket the saved
// alliances and the event's format would produce, for the dialog that sets M1's time.
func (s *Server) handlePlanPlayoffs(w http.ResponseWriter, r *http.Request, _ auth.User) {
	settings, err := s.Events.Settings(r.Context())
	if err != nil {
		s.writeDomainError(w, "plan playoffs", err)
		return
	}
	alliances, err := s.Events.Alliances(r.Context())
	if err != nil {
		s.writeDomainError(w, "plan playoffs", err)
		return
	}
	format := playoff.Format(settings.PlayoffFormat)
	matches, breaks, err := results.PlanPlayoffs(format, len(alliances))
	if err != nil {
		s.writeDomainError(w, "plan playoffs", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"format": format, "matches": matches, "breaks": breaks})
}

func (s *Server) handleGeneratePlayoffs(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Format playoff.Format `json:"format"`
		// StartTime is when M1 is scheduled; without it the matches get no times.
		StartTime       *time.Time `json:"startTime,omitempty"`
		IntervalSeconds int        `json:"intervalSeconds,omitempty"`
		Breaks          []struct {
			BeforeMatchKey string `json:"beforeMatchKey"`
			Seconds        int    `json:"seconds"`
			Label          string `json:"label"`
		} `json:"breaks,omitempty"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// The event settings decide the format; a request may still name one.
	if body.Format == "" {
		settings, err := s.Events.Settings(r.Context())
		if err != nil {
			s.writeDomainError(w, "generate playoffs", err)
			return
		}
		body.Format = playoff.Format(settings.PlayoffFormat)
	}
	var timing *results.PlayoffTiming
	if body.StartTime != nil {
		timing = &results.PlayoffTiming{
			Start:    *body.StartTime,
			Interval: time.Duration(body.IntervalSeconds) * time.Second,
		}
		for _, planned := range body.Breaks {
			timing.Breaks = append(timing.Breaks, event.PlannedBreak{
				MatchType: field.MatchPlayoff, BeforeMatchKey: planned.BeforeMatchKey,
				Seconds: planned.Seconds, Label: planned.Label,
			})
		}
	}
	if _, err := s.Results.GeneratePlayoffs(r.Context(), body.Format, timing); err != nil {
		s.writeDomainError(w, "generate playoffs", err)
		return
	}
	// A bracket built with its times is the schedule people print and watch, so it
	// goes live at once instead of waiting on a separate activation.
	if timing != nil {
		if err := s.Events.ActivateLevel(r.Context(), field.MatchPlayoff); err != nil {
			s.writeDomainError(w, "activate playoffs", err)
			return
		}
	}
	s.audit(r, user.Username, "event.playoffs_generated", string(body.Format))
	s.handlePlayoffs(w, r)
}

func (s *Server) handleMatchState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.matchState(s.signedIn(r)))
}

func (s *Server) handleLoadMatch(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Key    string                  `json:"key"`
		Replay bool                    `json:"replay,omitempty"`
		Teams  *[field.NumStations]int `json:"teams,omitempty"`
		// ConfirmBackup makes any team outside its alliance a permanent backup.
		ConfirmBackup bool `json:"confirmBackup,omitempty"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.ConfirmBackup && body.Teams != nil {
		if err := s.Results.AddBackups(r.Context(), body.Key, *body.Teams); err != nil {
			s.writeDomainError(w, "add backup", err)
			return
		}
	}
	// A lineup other than the one on the field is a change by hand, which Nexus
	// then leaves alone.
	current, open := s.Flow.LineupMatch()
	changedByHand := body.Teams != nil && !(open && current.Key == body.Key && current.Teams == *body.Teams)
	// Marked before loading, so a Nexus poll in between cannot put its lineup back.
	markedNow := false
	if changedByHand && s.Nexus != nil {
		added, err := s.Nexus.LineupChangedByHand(r.Context(), body.Key)
		if err != nil {
			s.Log.Error("remember a lineup changed by hand", "match", body.Key, "error", err)
		}
		markedNow = added
	}
	if err := s.Flow.Load(r.Context(), body.Key, body.Replay, body.Teams); err != nil {
		if markedNow {
			if err := s.Nexus.FollowNexusLineup(r.Context(), body.Key); err != nil {
				s.Log.Error("forget a lineup change that did not load", "match", body.Key, "error", err)
			}
		}
		s.writeDomainError(w, "load match", err)
		return
	}
	s.audit(r, user.Username, "match.load", body.Key)
	writeJSON(w, http.StatusOK, s.Flow.State())
}

// scoreCommandRoles says who may send a score command. Referees call fouls and
// cards, scorers enter the game's own scoring and may also call a foul from their
// tablet, and the head referee and the match controller may do everything to
// correct a score. A hardware count from anyone but field staff would let people
// fake scoring.
func scoreCommandRoles(command string) []auth.Role {
	switch {
	case games.IsSensorCommand(command):
		return []auth.Role{auth.RoleFTA}
	case command == flow.CommandAddFoul:
		return []auth.Role{auth.RoleReferee, auth.RoleScorer, auth.RoleHeadRef, auth.RoleScorekeeper}
	case command == flow.CommandUpdateFoul, command == flow.CommandRemoveFoul, command == flow.CommandSetCard:
		return []auth.Role{auth.RoleReferee, auth.RoleHeadRef, auth.RoleScorekeeper}
	default:
		return []auth.Role{auth.RoleScorer, auth.RoleHeadRef, auth.RoleScorekeeper}
	}
}

func (s *Server) handleScoreCommand(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body flow.ScoreCommand
	if !decodeJSON(w, r, &body) {
		return
	}
	if !user.Can(scoreCommandRoles(body.Command)...) {
		writeProblem(w, http.StatusForbidden, "forbidden", messages.New("auth.forbidden"))
		return
	}
	// A scorer's own scoring is for their side; a foul they call may be against either.
	if body.Command != flow.CommandAddFoul && body.Alliance != "" && !scorerMaySide(user, body.Alliance) {
		writeProblem(w, http.StatusForbidden, "other-alliance", messages.New("scoring.other_alliance"))
		return
	}
	body.Actor = user.Username
	if err := s.Flow.ApplyScore(r.Context(), body); err != nil {
		s.writeDomainError(w, "score command", err)
		return
	}
	writeJSON(w, http.StatusOK, s.Flow.State().Live)
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request, user auth.User) {
	if err := s.Flow.Confirm(r.Context(), user.Username); err != nil {
		s.writeDomainError(w, "confirm score", err)
		return
	}
	s.audit(r, user.Username, "match.confirm", "")
	writeJSON(w, http.StatusOK, s.Flow.State())
}

func (s *Server) handleUnconfirm(w http.ResponseWriter, r *http.Request, user auth.User) {
	if err := s.Flow.Unconfirm(r.Context()); err != nil {
		s.writeDomainError(w, "withdraw confirmation", err)
		return
	}
	s.audit(r, user.Username, "match.unconfirm", "")
	writeJSON(w, http.StatusOK, s.Flow.State())
}

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Note string `json:"note,omitempty"`
		// Anyway commits although a scoring tablet or the head referee has not
		// submitted, after the scorekeeper confirmed going ahead without them.
		Anyway bool `json:"anyway,omitempty"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !body.Anyway {
		result, err := s.Flow.Commit(r.Context(), body.Note)
		if err != nil {
			s.writeDomainError(w, "commit", err)
			return
		}
		s.audit(r, user.Username, "match.commit", fmt.Sprintf("%s play %d", result.MatchKey, result.PlayNumber))
		writeJSON(w, http.StatusOK, s.Flow.State())
		return
	}
	result, missing, err := s.Flow.CommitAnyway(r.Context(), body.Note)
	if err != nil {
		s.writeDomainError(w, "commit", err)
		return
	}
	detail := fmt.Sprintf("%s play %d", result.MatchKey, result.PlayNumber)
	if len(missing) > 0 {
		s.audit(r, user.Username, "match.commit_without_all", detail+": "+strings.Join(missing, "; "))
	} else {
		s.audit(r, user.Username, "match.commit", detail)
	}
	writeJSON(w, http.StatusOK, s.Flow.State())
}

// handlePost publishes the result. With display=false the audience display is
// left as it is.
func (s *Server) handlePost(w http.ResponseWriter, r *http.Request, user auth.User) {
	post := s.Flow.Post
	if r.URL.Query().Get("display") == "false" {
		post = s.Flow.PostWithoutDisplay
	}
	result, err := post(r.Context())
	if err != nil {
		s.writeDomainError(w, "post", err)
		return
	}
	s.audit(r, user.Username, "match.post", fmt.Sprintf("%s play %d", result.MatchKey, result.PlayNumber))
	writeJSON(w, http.StatusOK, s.Flow.State())
}

func (s *Server) handleDiscard(w http.ResponseWriter, r *http.Request, user auth.User) {
	if err := s.Flow.Discard(r.Context()); err != nil {
		s.writeDomainError(w, "discard", err)
		return
	}
	s.audit(r, user.Username, "match.discard", "")
	writeJSON(w, http.StatusOK, s.Flow.State())
}

func (s *Server) handleEditResult(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Score   scoring.Document `json:"score"`
		Comment string           `json:"comment"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	key := r.PathValue("key")
	if err := s.Results.EditResult(r.Context(), key, body.Score, user.Username, body.Comment); err != nil {
		s.writeDomainError(w, "edit result", err)
		return
	}
	s.audit(r, user.Username, "match.edit", key+": "+body.Comment)
	w.WriteHeader(http.StatusNoContent)
}

// handleCorrectScore applies one game command to a correction being drafted and
// returns it with its totals. Nothing is stored until the correction is saved.
func (s *Server) handleCorrectScore(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var body struct {
		Score    scoring.Document `json:"score"`
		Command  string           `json:"command"`
		Alliance scoring.Alliance `json:"alliance"`
		Args     json.RawMessage  `json:"args"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	doc, live, err := s.Results.CorrectScore(r.Context(), r.PathValue("key"), body.Score, body.Command, body.Alliance, body.Args)
	if err != nil {
		s.writeDomainError(w, "correct score", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"score": doc, "live": live})
}

func (s *Server) handleOfficialResult(w http.ResponseWriter, r *http.Request) {
	// Committed results stay private until posted, including a replay of a match
	// whose earlier play was posted: that earlier play is still the public one.
	result, err := s.Results.Published(r.Context(), r.PathValue("key"))
	if err != nil {
		s.writeDomainError(w, "official result", err)
		return
	}
	if result == nil {
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("match.no_posted_result"))
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleEdits(w http.ResponseWriter, r *http.Request) {
	edits, err := s.Results.Edits(r.Context(), r.PathValue("key"))
	if err != nil {
		s.writeDomainError(w, "edits", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"edits": edits})
}

func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request, _ auth.User) {
	play, err := strconv.Atoi(r.PathValue("play"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("match.invalid_key"))
		return
	}
	ref := telemetry.MatchRef{Key: r.PathValue("key"), PlayNumber: play}
	export := s.Telemetry.WriteCSV
	if r.URL.Query().Get("kind") == "score" {
		export = s.Telemetry.WriteScoreCSV
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fmt.Sprintf("%s-p%d.csv", ref.Key, play)))
	if err := export(r.Context(), w, ref); err != nil {
		w.Header().Del("Content-Disposition")
		if errors.Is(err, telemetry.ErrNoData) {
			writeProblem(w, http.StatusNotFound, "not-found", messages.New("match.no_log"))
			return
		}
		s.internalError(w, "export telemetry", err)
	}
}
