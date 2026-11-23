package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/broadcast"
	"github.com/penguin04172/rallypilot-fms/internal/displays"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
	"github.com/penguin04172/rallypilot-fms/internal/results"
)

const (
	displayHeartbeat    = 15 * time.Second
	displayWriteTimeout = 5 * time.Second
	displayReadLimit    = 1024
	defaultStaticDir    = "static"
)

var sponsorImageTypes = []string{".png", ".jpg", ".jpeg", ".webp", ".gif"}

// routeDisplays registers managed displays and per-event static files.
func (s *Server) routeDisplays(mux *http.ServeMux) {
	roles := []auth.Role{auth.RoleFTA, auth.RoleScorekeeper}
	mux.HandleFunc("GET /api/v1/displays", s.requireRole(s.handleListDisplays, roles...))
	mux.HandleFunc("POST /api/v1/displays", s.requireRole(s.handleSaveDisplay, roles...))
	mux.HandleFunc("PUT /api/v1/displays/{id}", s.requireRole(s.handleSaveDisplay, roles...))
	mux.HandleFunc("DELETE /api/v1/displays/{id}", s.requireRole(s.handleDeleteDisplay, roles...))
	mux.HandleFunc("POST /api/v1/displays/{id}/reload", s.requireRole(s.handleDisplayCommand(displays.MessageReload), roles...))
	mux.HandleFunc("POST /api/v1/displays/{id}/identify", s.requireRole(s.handleDisplayCommand(displays.MessageIdentify), roles...))
	mux.HandleFunc("POST /api/v1/displays/assign", s.requireRole(s.handleAssignDisplay, roles...))
	mux.HandleFunc("POST /api/v1/displays/adopt", s.requireRole(s.handleAssignDisplay, roles...))
	mux.HandleFunc("GET /api/v1/displays/audience-rules", s.requireRole(s.handleGetAudienceRules, roles...))
	mux.HandleFunc("PUT /api/v1/displays/audience-rules", s.requireRole(s.handleSaveAudienceRules, roles...))
	mux.HandleFunc("GET /api/v1/displays/connect", s.handleDisplayConnect)
	mux.HandleFunc("GET /api/v1/displays/watch", s.handleDisplayWatch)
	mux.HandleFunc("GET /api/v1/displays/results/{key}", s.handleDisplayResult)
	mux.HandleFunc("GET /static/", s.handleStaticFile)
	mux.HandleFunc("GET /api/v1/static/sponsors", s.handleListSponsors)
}

func (s *Server) writeDisplayError(w http.ResponseWriter, operation string, err error) {
	switch {
	case errors.Is(err, displays.ErrInvalid):
		writeErrorProblem(w, http.StatusUnprocessableEntity, "invalid-display", err)
	case errors.Is(err, displays.ErrTooManyConnections):
		writeErrorProblem(w, http.StatusTooManyRequests, "connection-limit", err)
	default:
		s.writeDomainError(w, operation, err)
	}
}

func (s *Server) handleListDisplays(w http.ResponseWriter, r *http.Request, _ auth.User) {
	list, err := s.Displays.List(r.Context())
	if err != nil {
		s.writeDisplayError(w, "list displays", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"displays": list, "groups": s.displayHub.ByDevice()})
}

func (s *Server) handleSaveDisplay(w http.ResponseWriter, r *http.Request, user auth.User) {
	var display displays.Display
	if !decodeJSON(w, r, &display) {
		return
	}
	if id := r.PathValue("id"); id != "" {
		display.ID = id
	}
	if err := s.Displays.Save(r.Context(), display); err != nil {
		s.writeDisplayError(w, "save display", err)
		return
	}
	s.displayHub.Send(display.ID, displays.Message{Type: displays.MessageConfig, Display: &display})
	s.audit(r, user.Username, "display.saved", display.ID)
	writeJSON(w, http.StatusOK, display)
}

func (s *Server) handleDeleteDisplay(w http.ResponseWriter, r *http.Request, user auth.User) {
	id := r.PathValue("id")
	if err := s.Displays.Delete(r.Context(), id); err != nil {
		s.writeDisplayError(w, "delete display", err)
		return
	}
	s.audit(r, user.Username, "display.deleted", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDisplayCommand(kind string) func(http.ResponseWriter, *http.Request, auth.User) {
	return func(w http.ResponseWriter, r *http.Request, user auth.User) {
		id := r.PathValue("id")
		s.displayHub.Send(id, displays.Message{Type: kind})
		s.audit(r, user.Username, "display."+kind, id)
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleAssignDisplay gives a display to a browser, whether one showing a pairing code
// or a temporary screen being adopted. An existing display keeps its stored settings.
func (s *Server) handleAssignDisplay(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body struct {
		Code    string           `json:"code"`
		Token   string           `json:"token"`
		Display displays.Display `json:"display"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !s.displayHub.HasTarget(body.Code, body.Token) {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-display", messages.New("display.unknown_code"))
		return
	}
	display, err := s.Displays.Resolve(r.Context(), body.Display)
	if err != nil {
		s.writeDisplayError(w, "assign display", err)
		return
	}
	if display.Type == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-display", messages.New("display.choose_type"))
		return
	}
	if !s.displayHub.Assign(body.Code, body.Token, display) {
		writeProblem(w, http.StatusConflict, "conflict", messages.New("display.offline"))
		return
	}
	s.audit(r, user.Username, "display.assigned", display.ID)
	writeJSON(w, http.StatusOK, display)
}

// resolveConnectingDisplay turns a connecting page's URL into what it should show.
func (s *Server) resolveConnectingDisplay(ctx context.Context, r *http.Request) (displays.Display, string, error) {
	query := r.URL.Query()
	code := query.Get("code")
	if err := displays.CheckCode(code); err != nil {
		return displays.Display{}, "", err
	}
	requested := displays.Display{ID: query.Get("id"), Type: query.Get("type"), Params: map[string]string{}}
	for name, values := range query {
		if name != "id" && name != "type" && name != "code" {
			requested.Params[name] = values[0]
		}
	}
	if requested.ID != "" {
		resolved, err := s.Displays.Resolve(ctx, requested)
		return resolved, code, err
	}
	if requested.Type == "" {
		return requested, code, nil
	}
	// Temporary, so it is checked but not stored. The name only satisfies the check.
	candidate := requested
	candidate.ID = "temporary"
	return requested, code, displays.Validate(candidate)
}

// handleDisplayConnect holds a display page's link to the server. It needs no login,
// because displays are read-only and show only public data.
func (s *Server) handleDisplayConnect(w http.ResponseWriter, r *http.Request) {
	display, code, err := s.resolveConnectingDisplay(r.Context(), r)
	if err != nil {
		s.writeDisplayError(w, "connect display", err)
		return
	}
	connection, err := s.displayHub.Add(display, code, remoteHost(r), r.UserAgent())
	if err != nil {
		s.writeDisplayError(w, "connect display", err)
		return
	}
	defer s.displayHub.Disconnected(connection)

	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(displayReadLimit)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		s.readDisplayReports(ctx, socket, connection)
	}()

	send := func(message any) error {
		if instruction, isInstruction := message.(displays.Message); isInstruction {
			carriesClock := instruction.Type == displays.MessageConfig ||
				instruction.Type == displays.MessagePair ||
				instruction.Type == displays.MessageHeartbeat
			if carriesClock {
				instruction.ServerTimeMs = time.Now().UnixMilli()
			}
			message = instruction
		}
		data, err := json.Marshal(message)
		if err != nil {
			return err
		}
		writeCtx, stop := context.WithTimeout(ctx, displayWriteTimeout)
		defer stop()
		return socket.Write(writeCtx, websocket.MessageText, data)
	}
	if err := send(displays.Message{Type: displays.MessageConfig, Display: &display, IP: connection.IP}); err != nil {
		return
	}
	var subscription *broadcast.Subscription
	var frames <-chan broadcast.Frame
	subscribe := func() {
		if subscription != nil {
			subscription.Close()
		}
		if s.Broadcast != nil {
			subscription = s.Broadcast.Hub.Subscribe(displays.DisplayTopics[display.Type])
			frames = subscription.Messages()
		}
	}
	subscribe()
	defer func() {
		if subscription != nil {
			subscription.Close()
		}
	}()
	heartbeat := time.NewTicker(displayHeartbeat)
	defer heartbeat.Stop()
	for {
		var message displays.Message
		select {
		case <-ctx.Done():
			return
		case frame, open := <-frames:
			if !open {
				return
			}
			if err := send(frame); err != nil {
				return
			}
			continue
		case message = <-connection.Messages():
		case <-heartbeat.C:
			message = displays.Message{Type: displays.MessageHeartbeat}
		}
		if err := send(message); err != nil {
			return
		}
		if message.Display != nil && message.Display.Type != display.Type {
			display = *message.Display
			subscribe()
		}
	}
}

func (s *Server) readDisplayReports(ctx context.Context, socket *websocket.Conn, connection *displays.Connection) {
	for {
		_, data, err := socket.Read(ctx)
		if err != nil {
			return
		}
		var viewport struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		if json.Unmarshal(data, &viewport) == nil {
			s.displayHub.Seen(connection, viewport.Width, viewport.Height)
		}
	}
}

// handleDisplayResult gives the results screen everything about a posted match.
func (s *Server) handleDisplayResult(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	result, err := s.Results.Published(r.Context(), key)
	if err != nil {
		s.writeDomainError(w, "display result", err)
		return
	}
	if result == nil {
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("display.no_result"))
		return
	}
	match, err := event.GetMatch(r.Context(), s.Displays.Database, key)
	if err != nil {
		s.writeDomainError(w, "display match", err)
		return
	}
	rules, err := results.LoadRules(r.Context(), s.Displays.Database)
	if err != nil {
		s.writeDomainError(w, "display rules", err)
		return
	}
	totals, err := rules.Totals(result.Doc)
	if err != nil {
		s.writeDomainError(w, "display totals", err)
		return
	}
	changes, err := s.Displays.RankChanges(r.Context(), result, rules)
	if err != nil {
		s.writeDomainError(w, "rank changes", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"match": match, "result": result, "totals": totals, "rankChanges": changes,
	})
}

func (s *Server) staticDir() string {
	if s.StaticDir == "" {
		return defaultStaticDir
	}
	return s.StaticDir
}

// handleStaticFile serves per-event files beside the executable. os.Root keeps every
// request inside that directory, and only regular files are served, so no listings.
func (s *Server) handleStaticFile(w http.ResponseWriter, r *http.Request) {
	root, err := os.OpenRoot(s.staticDir())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file, err := root.Open(strings.TrimPrefix(r.URL.Path, "/static/"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func (s *Server) handleListSponsors(w http.ResponseWriter, _ *http.Request) {
	names := []string{}
	// A missing directory just means no sponsors.
	entries, _ := os.ReadDir(filepath.Join(s.staticDir(), "sponsors"))
	for _, entry := range entries {
		if !entry.IsDir() && slices.Contains(sponsorImageTypes, strings.ToLower(filepath.Ext(entry.Name()))) {
			names = append(names, entry.Name())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sponsors": names})
}

func (s *Server) handleGetAudienceRules(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	writeJSON(w, http.StatusOK, s.Presentation.AutoSwitch())
}

// handleSaveAudienceRules changes when the audience display switches by itself.
func (s *Server) handleSaveAudienceRules(w http.ResponseWriter, r *http.Request, user auth.User) {
	var rules presentation.AutoSwitch
	if !decodeJSON(w, r, &rules) {
		return
	}
	if err := rules.Validate(); err != nil {
		s.writeDomainError(w, "save audience rules", err)
		return
	}
	if s.AudienceRules != nil {
		if err := s.AudienceRules.Save(r.Context(), rules); err != nil {
			s.writeDomainError(w, "save audience rules", err)
			return
		}
	}
	if err := s.Presentation.SetAutoSwitch(rules); err != nil {
		s.writeDomainError(w, "save audience rules", err)
		return
	}
	s.audit(r, user.Username, "presentation.rules", "")
	writeJSON(w, http.StatusOK, s.Presentation.AutoSwitch())
}

// handleDisplayWatch feeds the console's display preview. It subscribes like a
// display of that type but never registers, so previews do not appear among the
// screens operators manage.
func (s *Server) handleDisplayWatch(w http.ResponseWriter, r *http.Request) {
	topics, known := displays.DisplayTopics[r.URL.Query().Get("type")]
	if !known {
		writeProblem(w, http.StatusBadRequest, "invalid-display-type", messages.New("display.invalid_type"))
		return
	}
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(displayReadLimit)
	ctx := socket.CloseRead(r.Context())
	var frames <-chan broadcast.Frame
	if s.Broadcast != nil {
		subscription := s.Broadcast.Hub.Subscribe(topics)
		defer subscription.Close()
		frames = subscription.Messages()
	}
	heartbeat := time.NewTicker(displayHeartbeat)
	defer heartbeat.Stop()
	send := func(message any) error {
		data, err := json.Marshal(message)
		if err != nil {
			return err
		}
		writeCtx, cancel := context.WithTimeout(ctx, displayWriteTimeout)
		defer cancel()
		return socket.Write(writeCtx, websocket.MessageText, data)
	}
	if err := send(displays.Message{Type: displays.MessageHeartbeat, ServerTimeMs: time.Now().UnixMilli()}); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case frame, open := <-frames:
			if !open {
				return
			}
			if err := send(frame); err != nil {
				return
			}
		case <-heartbeat.C:
			if err := send(displays.Message{Type: displays.MessageHeartbeat, ServerTimeMs: time.Now().UnixMilli()}); err != nil {
				return
			}
		}
	}
}
