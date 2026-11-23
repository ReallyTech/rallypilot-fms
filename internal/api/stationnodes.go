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
	"github.com/penguin04172/rallypilot-fms/internal/stationnode"
)

const (
	stationReadLimit    = 1 << 10
	stationStateRefresh = time.Second
	stationHeartbeat    = 5 * time.Second
	stationPushPoll     = 50 * time.Millisecond
	stationWriteTimeout = 5 * time.Second
)

func (s *Server) routeStationNodes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/station-nodes/connect", s.handleStationConnect)
	mux.HandleFunc("GET /api/v1/station-nodes",
		s.requireRole(s.handleListStationNodes, auth.RoleFTA))
	mux.HandleFunc("POST /api/v1/station-nodes/assign",
		s.requireRole(s.handleAssignStationNode, auth.RoleFTA))
	mux.HandleFunc("PUT /api/v1/station-nodes/{id}",
		s.requireRole(s.handleUpdateStationNode, auth.RoleFTA))
	mux.HandleFunc("DELETE /api/v1/station-nodes/{id}",
		s.requireRole(s.handleDeleteStationNode, auth.RoleFTA))
	mux.HandleFunc("POST /api/v1/station-nodes/{id}/identify",
		s.requireRole(s.handleIdentifyStationNode, auth.RoleFTA))
}

func (s *Server) stationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, stationnode.ErrUnknown):
		writeProblem(w, http.StatusUnauthorized, "unknown-node", messages.New("station_node.unknown"))
	case errors.Is(err, stationnode.ErrInvalid):
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-node", messages.New("station_node.invalid"))
	case errors.Is(err, stationnode.ErrLimit):
		writeProblem(w, http.StatusTooManyRequests, "connection-limit", messages.New("station_node.too_many_connections"))
	default:
		s.internalError(w, "station node", err)
	}
}

func (s *Server) stationEnabled(w http.ResponseWriter) bool {
	if s.StationNodes == nil {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("station_node.unavailable"))
		return false
	}
	return true
}

func (s *Server) handleListStationNodes(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.stationEnabled(w) {
		return
	}
	nodes, pending, err := s.StationNodes.List(r.Context())
	if err != nil {
		s.stationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "pending": pending})
}

func (s *Server) handleAssignStationNode(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.stationEnabled(w) {
		return
	}
	var body struct {
		Code    string `json:"code"`
		Station string `json:"station"`
		Label   string `json:"label"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !stationnode.CheckCode(body.Code) {
		s.stationError(w, stationnode.ErrInvalid)
		return
	}
	node, err := s.StationNodes.Change(r.Context(), "", body.Code, body.Station, body.Label)
	if err != nil {
		s.stationError(w, err)
		return
	}
	s.audit(r, user.Username, "station-node.assigned", node.ID+" "+node.Station)
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handleUpdateStationNode(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.stationEnabled(w) {
		return
	}
	var body struct {
		Station string `json:"station"`
		Label   string `json:"label"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	node, err := s.StationNodes.Change(r.Context(), r.PathValue("id"), "", body.Station, body.Label)
	if err != nil {
		s.stationError(w, err)
		return
	}
	s.audit(r, user.Username, "station-node.assigned", node.ID+" "+node.Station)
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handleDeleteStationNode(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.stationEnabled(w) {
		return
	}
	id := r.PathValue("id")
	if err := s.StationNodes.Delete(r.Context(), id); err != nil {
		s.stationError(w, err)
		return
	}
	s.audit(r, user.Username, "station-node.revoked", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleIdentifyStationNode(w http.ResponseWriter, r *http.Request, user auth.User) {
	if !s.stationEnabled(w) {
		return
	}
	id := r.PathValue("id")
	s.StationNodes.Identify(id)
	s.audit(r, user.Username, "station-node.identify", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStationConnect(w http.ResponseWriter, r *http.Request) {
	if !s.stationEnabled(w) {
		return
	}
	token := ""
	if header := r.Header.Get("Authorization"); header != "" {
		if !strings.HasPrefix(header, "Bearer ") || len(header) <= 7 {
			writeProblem(w, http.StatusUnauthorized, "unknown-node", messages.New("station_node.bad_credentials"))
			return
		}
		token = strings.TrimPrefix(header, "Bearer ")
	}
	connection, err := s.StationNodes.Connect(r.Context(), token, r.URL.Query().Get("code"), remoteHost(r))
	if err != nil {
		s.stationError(w, err)
		return
	}
	defer s.StationNodes.Disconnect(connection)
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(stationReadLimit)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		for {
			kind, data, err := socket.Read(ctx)
			if err != nil {
				return
			}
			report, decodeErr := stationnode.DecodeReport(data)
			if kind != websocket.MessageText || decodeErr != nil || s.StationNodes.Report(connection, report) != nil {
				return
			}
		}
	}()
	send := func(message stationnode.Message) error {
		data, err := json.Marshal(message)
		if err != nil {
			return err
		}
		writeCtx, stop := context.WithTimeout(ctx, stationWriteTimeout)
		defer stop()
		return socket.Write(writeCtx, websocket.MessageText, data)
	}
	ticker := time.NewTicker(stationPushPoll)
	defer ticker.Stop()
	var revision uint64
	seconds := -1
	lastSent := time.Now()
	lastState := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-connection.Messages():
			if !ok {
				return
			}
			if send(message) != nil {
				return
			}
			lastSent = time.Now()
			if message.Type == "revoked" || message.Type == "replaced" {
				return
			}
		case now := <-ticker.C:
			station := s.StationNodes.Station(connection)
			snapshot := s.StationNodes.Snapshot()
			if station != "" && snapshot != nil &&
				(snapshot.Revision != revision || snapshot.SecondsRemaining != seconds ||
					now.Sub(lastState) >= stationStateRefresh) {
				if send(stationnode.Message{Type: "state", Station: station, Snapshot: snapshot}) != nil {
					return
				}
				revision = snapshot.Revision
				seconds = snapshot.SecondsRemaining
				lastSent = now
				lastState = now
			} else if now.Sub(lastSent) >= stationHeartbeat {
				if send(stationnode.Message{Type: "heartbeat"}) != nil {
					return
				}
				lastSent = now
			}
		}
	}
}
