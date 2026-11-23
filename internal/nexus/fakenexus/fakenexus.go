// Package fakenexus stands in for Nexus for FRC: the event status, pits and
// AutoQueue endpoints FMS uses, and the page that hands out an AutoQueue key.
package fakenexus

import (
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/penguin04172/rallypilot-fms/internal/nexus"
)

// Server is a fake Nexus. Its fields may be read and changed under Lock.
type Server struct {
	sync.Mutex
	EventCode    string
	APIKey       string
	AutoQueueKey string
	Status       nexus.EventStatus
	Pits         map[string]string
	// Received lists the AutoQueue events, in order.
	Received []nexus.AutoQueueEvent
	// Fail makes every API request answer 500.
	Fail bool
	// Decline, when set, answers AutoQueue events with 400 and this reason, as
	// Nexus does when it takes an event but does not move queuing on.
	Decline string

	http *httptest.Server
}

// Start runs a fake Nexus on a local port.
func Start(eventCode string) *Server {
	s := newServer(eventCode)
	s.http = httptest.NewServer(s)
	return s
}

// Listen runs a fake Nexus on the given address, such as ":8096".
func Listen(addr, eventCode string) (*Server, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := newServer(eventCode)
	s.http = httptest.NewUnstartedServer(s)
	s.http.Listener.Close()
	s.http.Listener = listener
	s.http.Start()
	return s, nil
}

func newServer(eventCode string) *Server {
	return &Server{
		EventCode:    eventCode,
		APIKey:       "fake-api-key",
		AutoQueueKey: "fake-auto-queue-key",
		Status:       nexus.EventStatus{EventKey: eventCode, Matches: []nexus.Match{}},
		Pits:         map[string]string{},
	}
}

// URL is the fake site's base address.
func (s *Server) URL() string { return s.http.URL }

// Close stops the server.
func (s *Server) Close() { s.http.Close() }

// Events returns the AutoQueue events received so far.
func (s *Server) Events() []nexus.AutoQueueEvent {
	s.Lock()
	defer s.Unlock()
	return append([]nexus.AutoQueueEvent(nil), s.Received...)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	prefix := "/api/v1/event/" + s.EventCode
	switch {
	case r.URL.Path == "/event/"+s.EventCode+"/auto-queue":
		s.keyPage(w)
		return
	case s.Fail:
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	case r.Method == http.MethodPost && r.URL.Path == prefix+"/auto-queue":
		if r.URL.Query().Get("key") != s.AutoQueueKey {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"response": "Invalid AutoQueue key"})
			return
		}
		var event nexus.AutoQueueEvent
		if json.NewDecoder(r.Body).Decode(&event) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"response": "Bad request"})
			return
		}
		s.Received = append(s.Received, event)
		if s.Decline != "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"response": s.Decline})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"response": "Updated queuing status"})
		return
	case strings.HasPrefix(r.URL.Path, "/api/v1/event/") && !strings.HasPrefix(r.URL.Path, prefix):
		http.Error(w, "Event not found", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Nexus-Api-Key") == "" {
		http.Error(w, "Missing API key", http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Nexus-Api-Key") != s.APIKey {
		http.Error(w, "Invalid API key", http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case prefix:
		writeJSON(w, http.StatusOK, s.Status)
	case prefix + "/pits":
		writeJSON(w, http.StatusOK, s.Pits)
	default:
		http.NotFound(w, r)
	}
}

// keyPage hands the AutoQueue key to the page that opened it, as Nexus does
// once a lead queuer approves.
func (s *Server) keyPage(w http.ResponseWriter) {
	key, _ := json.Marshal(s.AutoQueueKey)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Fake Nexus</title>
<p>Fake Nexus: AutoQueue key for %s</p>
<script>if (window.opener) { window.opener.postMessage(%s, "*"); window.close(); }</script>`,
		html.EscapeString(s.EventCode), key)
}

// Team turns a team number into Nexus's team string.
func Team(number int) *string {
	text := fmt.Sprint(number)
	return &text
}
