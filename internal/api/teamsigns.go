package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/teamsign"
)

const teamsignWriteTimeout = 5 * time.Second

func (s *Server) routeTeamsigns(mux *http.ServeMux) {
	// The agent proves itself with its token, or waits with a pairing code.
	mux.HandleFunc("GET /api/v1/teamsigns/connect", s.handleTeamsignConnect)
	watch := []auth.Role{auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper}
	manage := []auth.Role{auth.RoleAdmin, auth.RoleFTA}
	mux.HandleFunc("GET /api/v1/teamsigns", s.requireRole(s.handleListTeamsigns, watch...))
	mux.HandleFunc("POST /api/v1/teamsigns/pair", s.requireRole(s.handlePairTeamsign, manage...))
	mux.HandleFunc("PUT /api/v1/teamsigns/{id}", s.requireRole(s.handleChangeTeamsign, manage...))
	mux.HandleFunc("DELETE /api/v1/teamsigns/{id}", s.requireRole(s.handleDeleteTeamsign, manage...))
	// These only change what a sign shows, so the scorekeeper may use them too.
	mux.HandleFunc("POST /api/v1/teamsigns/{id}/identify", s.requireRole(s.handleIdentifyTeamsign, watch...))
	mux.HandleFunc("POST /api/v1/teamsigns/{id}/brightness", s.requireRole(s.handleTeamsignBrightness, watch...))
	mux.HandleFunc("POST /api/v1/teamsigns/{id}/sound", s.requireRole(s.handleTeamsignSound, watch...))
	mux.HandleFunc("POST /api/v1/teamsigns/{id}/test-sound", s.requireRole(s.handleTeamsignTestSound, watch...))
	mux.HandleFunc("POST /api/v1/teamsigns/{id}/display-power", s.requireRole(s.handleTeamsignDisplayPower, watch...))
	mux.HandleFunc("POST /api/v1/teamsigns/{id}/force-screen", s.requireRole(s.handleTeamsignForceScreen, watch...))
}

func (s *Server) teamsignsAvailable(w http.ResponseWriter) bool {
	if s.Teamsigns == nil {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("teamsign.unavailable"))
		return false
	}
	return true
}

func (s *Server) writeTeamsignError(w http.ResponseWriter, operation string, err error) {
	if errors.Is(err, teamsign.ErrUnknown) {
		writeProblem(w, http.StatusNotFound, "unknown-teamsign", messages.New("teamsign.unknown"))
		return
	}
	s.writeDomainError(w, operation, err)
}

func (s *Server) handleTeamsignConnect(w http.ResponseWriter, r *http.Request) {
	if !s.teamsignsAvailable(w) {
		return
	}
	token := ""
	if header := r.Header.Get("Authorization"); header != "" {
		if !strings.HasPrefix(header, "Bearer ") || len(header) <= len("Bearer ") {
			writeProblem(w, http.StatusUnauthorized, "unknown-teamsign", messages.New("teamsign.unknown"))
			return
		}
		token = strings.TrimPrefix(header, "Bearer ")
	}
	connection, err := s.Teamsigns.Connect(r.Context(), token, r.URL.Query().Get("code"), remoteHost(r))
	if errors.Is(err, teamsign.ErrUnknown) {
		// A sign that was unpaired: its agent drops the token and shows a code.
		writeProblem(w, http.StatusUnauthorized, "unknown-teamsign", messages.New("teamsign.unknown"))
		return
	}
	if err != nil {
		s.writeDomainError(w, "teamsign connect", err)
		return
	}
	defer s.Teamsigns.Disconnect(connection)
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(teamsign.ReadLimit)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		for {
			kind, data, err := socket.Read(ctx)
			if err != nil || kind != websocket.MessageText {
				return
			}
			if err := s.Teamsigns.Receive(ctx, connection, data); err != nil {
				s.Log.Warn("teamsign: bad message", "ip", remoteHost(r), "error", err)
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-connection.Done():
			// Drain what was queued, such as the unpaired notice, before closing.
			for {
				select {
				case message := <-connection.Messages():
					if writeTeamsign(ctx, socket, message) != nil {
						return
					}
					continue
				default:
				}
				break
			}
			socket.Close(websocket.StatusCode(connection.CloseCode()), "")
			return
		case message := <-connection.Messages():
			if writeTeamsign(ctx, socket, message) != nil {
				return
			}
		}
	}
}

func writeTeamsign(ctx context.Context, socket *websocket.Conn, message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	writeCtx, stop := context.WithTimeout(ctx, teamsignWriteTimeout)
	defer stop()
	return socket.Write(writeCtx, websocket.MessageText, data)
}

func (s *Server) handleListTeamsigns(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	signs, pending, err := s.Teamsigns.List(r.Context())
	if err != nil {
		s.writeTeamsignError(w, "list teamsigns", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"signs": signs, "pending": pending})
}

func (s *Server) handlePairTeamsign(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	var body struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Station string `json:"station"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	sign, err := s.Teamsigns.Pair(r.Context(), body.Code, body.Name, body.Station)
	if err != nil {
		s.writeTeamsignError(w, "pair teamsign", err)
		return
	}
	s.audit(r, user.Username, "teamsign.paired", sign.ID+" "+sign.Station)
	writeJSON(w, http.StatusOK, sign)
}

func (s *Server) handleChangeTeamsign(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	var body struct {
		Name    string `json:"name"`
		Station string `json:"station"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	sign, err := s.Teamsigns.Change(r.Context(), r.PathValue("id"), body.Name, body.Station)
	if err != nil {
		s.writeTeamsignError(w, "change teamsign", err)
		return
	}
	s.audit(r, user.Username, "teamsign.assigned", sign.ID+" "+sign.Station)
	writeJSON(w, http.StatusOK, sign)
}

func (s *Server) handleDeleteTeamsign(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	id := r.PathValue("id")
	if err := s.Teamsigns.Delete(r.Context(), id); err != nil {
		s.writeTeamsignError(w, "delete teamsign", err)
		return
	}
	s.audit(r, user.Username, "teamsign.unpaired", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleIdentifyTeamsign(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	var body struct {
		Seconds int `json:"seconds"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Teamsigns.Identify(r.PathValue("id"), body.Seconds); err != nil {
		s.writeTeamsignError(w, "identify teamsign", err)
		return
	}
	s.audit(r, user.Username, "teamsign.identify", r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTeamsignBrightness(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	var body struct {
		Brightness int `json:"brightness"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Teamsigns.SetBrightness(r.PathValue("id"), body.Brightness); err != nil {
		s.writeTeamsignError(w, "teamsign brightness", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTeamsignSound(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	// Either field may be left out; the sign keeps what is not sent.
	var body struct {
		Volume  *int  `json:"volume"`
		Enabled *bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Teamsigns.SetSound(r.PathValue("id"), body.Volume, body.Enabled); err != nil {
		s.writeTeamsignError(w, "teamsign sound", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTeamsignTestSound(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	var body struct {
		Sound string `json:"sound"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Teamsigns.TestSound(r.PathValue("id"), body.Sound); err != nil {
		s.writeTeamsignError(w, "teamsign test sound", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTeamsignDisplayPower(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	var body struct {
		Output string `json:"output"`
		On     bool   `json:"on"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Teamsigns.SetDisplayPower(r.PathValue("id"), body.Output, body.On); err != nil {
		s.writeTeamsignError(w, "teamsign display power", err)
		return
	}
	s.audit(r, user.Username, "teamsign.display_power", r.PathValue("id")+" "+body.Output)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTeamsignForceScreen(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.teamsignsAvailable(w) {
		return
	}
	// An empty or missing screen lets the sign follow FMS again.
	var body struct {
		Screen string `json:"screen"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.Teamsigns.ForceScreen(r.PathValue("id"), body.Screen); err != nil {
		s.writeTeamsignError(w, "teamsign force screen", err)
		return
	}
	s.audit(r, user.Username, "teamsign.force_screen", r.PathValue("id")+" "+body.Screen)
	w.WriteHeader(http.StatusNoContent)
}
