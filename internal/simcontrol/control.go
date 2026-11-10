// Package simcontrol provides optional local simulator control endpoints.
package simcontrol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"time"
)

// Handler builds the common control API. Fault callbacks must validate before changing state.
func Handler(state func() any, fault func(json.RawMessage) error, reset func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { JSON(w, map[string]bool{"ok": true}) })
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) { JSON(w, state()) })
	mux.HandleFunc("POST /fault", func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		if err := Decode(r, &body); err != nil {
			Error(w, err)
			return
		}
		if err := fault(body); err != nil {
			Error(w, err)
			return
		}
		log.Printf("Simulator fault changed: %s", body)
		JSON(w, state())
	})
	mux.HandleFunc("POST /reset", func(w http.ResponseWriter, r *http.Request) {
		reset()
		log.Print("Simulator faults reset")
		JSON(w, state())
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("Control request: %s %s", r.Method, r.URL.Path)
		mux.ServeHTTP(w, r)
	})
}

// Decode rejects unknown fields and trailing input to prevent accidental fault changes.
func Decode(r *http.Request, value any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("expected one JSON object")
	}
	return nil
}

// Parse decodes a fault object with strict field checking.
func Parse(body json.RawMessage, value any) error {
	if len(body) == 0 || body[0] != '{' {
		return fmt.Errorf("expected a JSON object")
	}
	request := &http.Request{Body: io.NopCloser(bytes.NewReader(body))}
	return Decode(request, value)
}

// JSON writes a JSON response.
func JSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// Error writes the control API's English error format.
func Error(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	JSON(w, map[string]string{"error": err.Error()})
}

// Start starts an optional control listener and rejects public binding by default.
func Start(address string, allowAny bool, handler http.Handler) (*http.Server, error) {
	if address == "" {
		return nil, nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) && !allowAny {
		log.Printf("Refusing non-loopback control address %s: unauthenticated API", address)
		return nil, fmt.Errorf("control address must be loopback; use -control-any to override")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("Control server: %v", err)
		}
	}()
	return server, nil
}
