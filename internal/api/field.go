package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"github.com/coder/websocket"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/flow"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
)

const (
	// StreamVersion is the broadcast format version. See api/field-stream-v1.schema.json.
	StreamVersion = 1

	streamPollPeriod    = 100 * time.Millisecond
	streamRefreshPeriod = time.Second
	streamWriteTimeout  = 5 * time.Second
)

// streamSessionCheckPeriod is how often a staff subscriber's login is checked
// again, so a stream opened while signed in stops showing the score under
// review soon after its user logs out or goes idle. Tests shorten it.
var streamSessionCheckPeriod = 5 * time.Second

// streamMessage is one broadcast frame.
type streamMessage struct {
	Version  int             `json:"version"`
	Type     string          `json:"type"`
	Snapshot *arena.Snapshot `json:"snapshot"`
	// Match carries the current match and live score; schema in match-state.
	Match *flow.State `json:"match,omitempty"`
	// Presentation says what the audience display shows.
	Presentation *presentation.State `json:"presentation,omitempty"`
}

func (s *Server) routeField(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/field/state", s.handleFieldState)
	mux.HandleFunc("GET /api/v1/field/stream", s.handleFieldStream)
	mux.HandleFunc("POST /api/v1/field/commands", s.requireRole(s.handleFieldCommand,
		auth.RoleFTA, auth.RoleScorekeeper, auth.RoleHeadRef))
}

func (s *Server) handleFieldState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Arena.Snapshot())
}

// handleFieldStream broadcasts field state. It is read-only and needs no login
// so displays and external devices can subscribe; snapshots hold no secrets.
// Signed-in staff see the score under review; everyone else sees the score as the
// match ended until it is posted. A browser that signs in or out opens a new
// stream, since a WebSocket keeps the cookies it was opened with.
func (s *Server) handleFieldStream(w http.ResponseWriter, r *http.Request) {
	staff := s.signedIn(r)
	staffCheckedAt := time.Now()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	s.fieldStreams.Add(1)
	defer s.fieldStreams.Add(-1)
	conn.SetReadLimit(1024)
	// Subscribers send nothing; this also notices when they disconnect.
	ctx := conn.CloseRead(r.Context())

	ticker := time.NewTicker(streamPollPeriod)
	defer ticker.Stop()

	var lastRevision uint64
	lastSeconds := -1
	var lastSent time.Time
	var lastScore scoring.Live
	var lastPresentation uint64
	for {
		// Reading the published snapshot keeps subscribers off the control loop,
		// and a slow subscriber only delays itself.
		if staff && time.Since(staffCheckedAt) >= streamSessionCheckPeriod {
			staff = s.sessionStillActive(r)
			staffCheckedAt = time.Now()
		}
		snapshot := s.Arena.Snapshot()
		state := s.matchState(staff)
		screens := s.Presentation.State()
		if snapshot.Revision != lastRevision || snapshot.SecondsRemaining != lastSeconds ||
			screens.Revision != lastPresentation ||
			!reflect.DeepEqual(state.Live, lastScore) || time.Since(lastSent) >= streamRefreshPeriod {
			data, err := json.Marshal(streamMessage{
				Version: StreamVersion, Type: "snapshot", Snapshot: snapshot, Match: &state, Presentation: &screens,
			})
			if err != nil {
				s.Log.Error("encode field snapshot", "error", err)
				return
			}
			writeCtx, cancel := context.WithTimeout(ctx, streamWriteTimeout)
			err = conn.Write(writeCtx, websocket.MessageText, data)
			cancel()
			if err != nil {
				return
			}
			lastRevision = snapshot.Revision
			lastSeconds = snapshot.SecondsRemaining
			lastScore = state.Live
			lastPresentation = screens.Revision
			lastSent = time.Now()
		}
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return
		case <-ticker.C:
		}
	}
}

type fieldCommandRequest struct {
	Command string `json:"command"`
	Station string `json:"station,omitempty"`
	Bypass  bool   `json:"bypass,omitempty"`
	// On turns a switch such as the field reset request on or off.
	On    bool             `json:"on,omitempty"`
	Match *arena.MatchInfo `json:"match,omitempty"`
}

func (s *Server) handleFieldCommand(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body fieldCommandRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	err := s.runFieldCommand(r.Context(), user, body)
	detail := body.Station
	if err != nil {
		detail = fmt.Sprintf("%s rejected: %v", body.Station, err)
	}
	s.audit(r, user.Username, "field."+body.Command, detail)

	var blockedErr *arena.BlockedError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, s.Arena.Snapshot())
	case errors.Is(err, errForbiddenCommand):
		writeProblem(w, http.StatusForbidden, "forbidden", messages.New("auth.forbidden"))
	case errors.As(err, &blockedErr):
		writeBlocked(w, blockedErr)
	case errors.Is(err, arena.ErrInvalid), errors.Is(err, errBadCommand):
		writeErrorProblem(w, http.StatusUnprocessableEntity, "invalid-command", err)
	case errors.Is(err, event.ErrConflict):
		writeErrorProblem(w, http.StatusConflict, "conflict", err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("field.unresponsive"))
	default:
		s.internalError(w, "field command", err)
	}
}

var (
	errBadCommand       = errors.New("bad command")
	errForbiddenCommand = errors.New("forbidden command")
)

func (s *Server) runFieldCommand(ctx context.Context, user auth.User, body fieldCommandRequest) error {
	station, stationErr := field.ParseStation(body.Station)
	needStation := func() error {
		if stationErr != nil {
			return fmt.Errorf("%w: %v", errBadCommand, stationErr)
		}
		return nil
	}
	// Head referees may stop a match, bypass a robot and signal field staff, but
	// not run a match.
	runsField := user.Can(auth.RoleFTA, auth.RoleScorekeeper)

	switch body.Command {
	case "abort":
		return s.Arena.Abort(ctx)
	case "estop":
		if err := needStation(); err != nil {
			return err
		}
		return s.Arena.EStop(ctx, station)
	case "field_estop":
		return s.Arena.FieldEStop(ctx)
	case "set_bypass":
		if err := needStation(); err != nil {
			return err
		}
		return s.Arena.SetBypass(ctx, station, body.Bypass)
	case "field_reset":
		if err := s.Arena.SetFieldReset(ctx, body.On); err != nil {
			return err
		}
		s.Presentation.FieldSignalChanged(presentation.StationFieldReset, body.On)
		return nil
	case "field_volunteers":
		if err := s.Arena.SetFieldVolunteers(ctx, body.On); err != nil {
			return err
		}
		s.Presentation.FieldSignalChanged(presentation.StationVolunteers, body.On)
		return nil
	}

	if !runsField {
		return errForbiddenCommand
	}
	switch body.Command {
	case "load_match":
		if body.Match == nil {
			return messages.Wrap(errBadCommand, "field.match_required")
		}
		return s.Flow.LoadTest(ctx, *body.Match)
	case "reset_network":
		return s.Arena.ResetNetwork(ctx)
	case "set_bypass_all":
		return s.Arena.SetBypassAll(ctx)
	case "start":
		// Robots may connect during a break so the field is ready when it ends.
		if s.Presentation.BreakRunning() {
			return &arena.BlockedError{Text: messages.New("break.still_running")}
		}
		return s.Arena.Start(ctx)
	case "reset":
		return s.Flow.Reset(ctx)
	}
	return messages.Wrap(errBadCommand, "field.unknown_command", "command", body.Command)
}

func writeBlocked(w http.ResponseWriter, err *arena.BlockedError) {
	conditions := err.Conditions
	if conditions == nil {
		conditions = []arena.Condition{}
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":       "urn:rallypilot:problem:blocked",
		"title":      http.StatusText(http.StatusConflict),
		"status":     http.StatusConflict,
		"detail":     err.Text.String(),
		"code":       err.Text.Code,
		"params":     err.Text.Params,
		"conditions": conditions,
	})
}
