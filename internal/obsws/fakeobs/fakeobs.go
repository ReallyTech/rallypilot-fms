// Package fakeobs is a small stand-in for OBS Studio's WebSocket server, enough
// for tests of scenes, recording and video settings.
package fakeobs

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	salt      = "fake-salt"
	challenge = "fake-challenge"
)

// Video is OBS's canvas and output size.
type Video struct {
	BaseWidth    int `json:"baseWidth"`
	BaseHeight   int `json:"baseHeight"`
	OutputWidth  int `json:"outputWidth"`
	OutputHeight int `json:"outputHeight"`
	FPSNumerator int `json:"fpsNumerator"`
	FPSDenom     int `json:"fpsDenominator"`
}

// Server is a fake OBS. Its fields may be read and changed under Lock.
type Server struct {
	sync.Mutex
	Password string
	// CannotPause makes PauseRecord do nothing, as OBS does when recording
	// shares the streaming encoder: the request succeeds and nothing pauses.
	CannotPause bool
	Streaming   bool
	Video       Video
	Program     string
	Scenes      []string
	// Inputs holds each input's settings; Items says which scenes show it.
	Inputs    map[string]map[string]any
	Items     map[string][]string
	Recording bool
	Paused    bool
	// FinishDelay keeps the output active for a while after StopRecord answers,
	// as real OBS does while it finishes writing the file.
	FinishDelay time.Duration
	// Filename is the profile's recording file name format.
	Filename string
	// Files are the recordings made, in order.
	Files []string
	// Calls lists every request, for tests that check the order of things.
	Calls []string

	http    *httptest.Server
	sockets []*websocket.Conn
}

// Start runs a fake OBS on a local port.
func Start() *Server {
	s := newServer()
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Listen runs a fake OBS on the given address, such as ":4455".
func Listen(addr string) (*Server, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := newServer()
	s.http = httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	s.http.Listener.Close()
	s.http.Listener = listener
	s.http.Start()
	return s, nil
}

func newServer() *Server {
	return &Server{
		Video:    Video{1280, 720, 1280, 720, 30, 1},
		Program:  "Scene",
		Scenes:   []string{"Scene"},
		Inputs:   map[string]map[string]any{},
		Items:    map[string][]string{},
		Filename: "%CCYY-%MM-%DD %hh-%mm-%ss",
	}
}

// Close stops the server and drops every connection.
func (s *Server) Close() {
	s.DropConnections()
	s.http.Close()
}

// DropConnections ends every client connection, as OBS closing would.
func (s *Server) DropConnections() {
	s.Lock()
	sockets := s.sockets
	s.sockets = nil
	s.Unlock()
	for _, socket := range sockets {
		socket.CloseNow()
	}
}

// Address is the host and port to connect to.
func (s *Server) Address() (string, int) {
	host, port, _ := net.SplitHostPort(s.http.Listener.Addr().String())
	number, _ := strconv.Atoi(port)
	return host, number
}

// CallsOf returns the requests made of the given types, in order.
func (s *Server) CallsOf(types ...string) []string {
	s.Lock()
	defer s.Unlock()
	var found []string
	for _, call := range s.Calls {
		if slices.Contains(types, call) {
			found = append(found, call)
		}
	}
	return found
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	socket, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"obswebsocket.json"}})
	if err != nil {
		return
	}
	defer socket.CloseNow()
	ctx := r.Context()
	hello := map[string]any{"obsWebSocketVersion": "5.5.0", "rpcVersion": 1}
	s.Lock()
	password := s.Password
	s.Unlock()
	if password != "" {
		hello["authentication"] = map[string]string{"challenge": challenge, "salt": salt}
	}
	if wsjson.Write(ctx, socket, map[string]any{"op": 0, "d": hello}) != nil {
		return
	}
	var identify struct {
		Op   int `json:"op"`
		Data struct {
			Authentication string `json:"authentication"`
		} `json:"d"`
	}
	if wsjson.Read(ctx, socket, &identify) != nil || identify.Op != 1 {
		return
	}
	if password != "" && identify.Data.Authentication != answer(password) {
		socket.Close(4009, "Authentication failed.")
		return
	}
	if wsjson.Write(ctx, socket, map[string]any{"op": 2, "d": map[string]int{"negotiatedRpcVersion": 1}}) != nil {
		return
	}
	s.Lock()
	s.sockets = append(s.sockets, socket)
	s.Unlock()
	var writeMu sync.Mutex
	send := func(message any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = wsjson.Write(context.Background(), socket, message)
	}
	for {
		var request struct {
			Op   int `json:"op"`
			Data struct {
				Type string          `json:"requestType"`
				ID   string          `json:"requestId"`
				Data json.RawMessage `json:"requestData"`
			} `json:"d"`
		}
		if wsjson.Read(ctx, socket, &request) != nil {
			return
		}
		if request.Op != 6 {
			continue
		}
		data, code, comment, events := s.handle(request.Data.Type, request.Data.Data)
		status := map[string]any{"result": code == 100, "code": code}
		if comment != "" {
			status["comment"] = comment
		}
		reply := map[string]any{"requestType": request.Data.Type, "requestId": request.Data.ID, "requestStatus": status}
		if data != nil {
			reply["responseData"] = data
		}
		send(map[string]any{"op": 7, "d": reply})
		for _, event := range events {
			send(map[string]any{"op": 5, "d": event})
		}
	}
}

func answer(password string) string {
	secret := sha256.Sum256([]byte(password + salt))
	sum := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(secret[:]) + challenge))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func recordEvent(state, path string) map[string]any {
	data := map[string]any{"outputActive": state == "OBS_WEBSOCKET_OUTPUT_STARTED" || state == "OBS_WEBSOCKET_OUTPUT_PAUSED" || state == "OBS_WEBSOCKET_OUTPUT_RESUMED", "outputState": state}
	if path != "" {
		data["outputPath"] = path
	}
	return map[string]any{"eventType": "RecordStateChanged", "eventIntent": 64, "eventData": data}
}

// handle answers one request: its data, status code, comment and any events.
func (s *Server) handle(kind string, raw json.RawMessage) (any, int, string, []any) {
	s.Lock()
	defer s.Unlock()
	s.Calls = append(s.Calls, kind)
	var in map[string]any
	_ = json.Unmarshal(raw, &in)
	text := func(name string) string { value, _ := in[name].(string); return value }
	switch kind {
	case "GetVersion":
		return map[string]any{"obsVersion": "31.0.0", "obsWebSocketVersion": "5.5.0"}, 100, "", nil
	case "GetVideoSettings":
		return s.Video, 100, "", nil
	case "SetVideoSettings":
		if s.Recording || s.Streaming {
			return nil, 500, "Video settings cannot be changed while an output is active.", nil
		}
		_ = json.Unmarshal(raw, &s.Video)
		return nil, 100, "", nil
	case "GetRecordStatus":
		return map[string]any{"outputActive": s.Recording, "outputPaused": s.Paused}, 100, "", nil
	case "GetStreamStatus":
		return map[string]any{"outputActive": s.Streaming}, 100, "", nil
	case "GetVirtualCamStatus":
		return map[string]any{"outputActive": false}, 100, "", nil
	case "GetRecordDirectory":
		return map[string]any{"recordDirectory": "C:/Videos"}, 100, "", nil
	case "GetProfileParameter":
		return map[string]any{"parameterValue": s.Filename}, 100, "", nil
	case "SetProfileParameter":
		s.Filename = text("parameterValue")
		return nil, 100, "", nil
	case "GetSceneList":
		scenes := []map[string]any{}
		for index, name := range s.Scenes {
			scenes = append(scenes, map[string]any{"sceneName": name, "sceneIndex": index})
		}
		return map[string]any{"scenes": scenes, "currentProgramSceneName": s.Program}, 100, "", nil
	case "CreateScene":
		if slices.Contains(s.Scenes, text("sceneName")) {
			return nil, 601, "A source already exists by that scene name.", nil
		}
		s.Scenes = append(s.Scenes, text("sceneName"))
		return nil, 100, "", nil
	case "GetInputSettings":
		settings, ok := s.Inputs[text("inputName")]
		if !ok {
			return nil, 600, "No source was found by the name of `" + text("inputName") + "`.", nil
		}
		return map[string]any{"inputSettings": settings}, 100, "", nil
	case "SetInputSettings":
		settings, ok := s.Inputs[text("inputName")]
		if !ok {
			return nil, 600, "No input found.", nil
		}
		given, _ := in["inputSettings"].(map[string]any)
		for name, value := range given {
			settings[name] = value
		}
		return nil, 100, "", nil
	case "CreateInput":
		name := text("inputName")
		if _, ok := s.Inputs[name]; ok {
			return nil, 601, "A source already exists by that input name.", nil
		}
		if !slices.Contains(s.Scenes, text("sceneName")) {
			return nil, 600, "No scene found.", nil
		}
		settings, _ := in["inputSettings"].(map[string]any)
		s.Inputs[name] = settings
		s.Items[name] = append(s.Items[name], text("sceneName"))
		return map[string]any{"sceneItemId": 1}, 100, "", nil
	case "GetSceneItemId":
		if !slices.Contains(s.Items[text("sourceName")], text("sceneName")) {
			return nil, 600, "No scene items were found.", nil
		}
		return map[string]any{"sceneItemId": 1}, 100, "", nil
	case "CreateSceneItem":
		s.Items[text("sourceName")] = append(s.Items[text("sourceName")], text("sceneName"))
		return map[string]any{"sceneItemId": 2}, 100, "", nil
	case "GetCurrentProgramScene":
		return map[string]any{"currentProgramSceneName": s.Program}, 100, "", nil
	case "SetCurrentProgramScene":
		if !slices.Contains(s.Scenes, text("sceneName")) {
			return nil, 600, "No scene found.", nil
		}
		s.Program = text("sceneName")
		return nil, 100, "", nil
	case "StartRecord":
		if s.Recording {
			return nil, 500, "", nil
		}
		s.Recording, s.Paused = true, false
		return nil, 100, "", []any{recordEvent("OBS_WEBSOCKET_OUTPUT_STARTED", "")}
	case "PauseRecord":
		if !s.Recording || s.Paused {
			return nil, 501, "", nil
		}
		if s.CannotPause {
			return nil, 100, "", nil
		}
		s.Paused = true
		return nil, 100, "", []any{recordEvent("OBS_WEBSOCKET_OUTPUT_PAUSED", "")}
	case "ResumeRecord":
		if !s.Paused {
			return nil, 501, "", nil
		}
		s.Paused = false
		return nil, 100, "", []any{recordEvent("OBS_WEBSOCKET_OUTPUT_RESUMED", "")}
	case "StopRecord":
		if !s.Recording {
			return nil, 501, "", nil
		}
		path := fmt.Sprintf("C:/Videos/%s.mkv", s.Filename)
		s.Files = append(s.Files, path)
		if s.FinishDelay > 0 {
			// The output stays active while the file is written, as in real OBS.
			s.Paused = false
			delay := s.FinishDelay
			go func() {
				time.Sleep(delay)
				s.Lock()
				s.Recording = false
				sockets := slices.Clone(s.sockets)
				s.Unlock()
				for _, socket := range sockets {
					_ = wsjson.Write(context.Background(), socket, map[string]any{"op": 5, "d": recordEvent("OBS_WEBSOCKET_OUTPUT_STOPPED", path)})
				}
			}()
			return map[string]any{"outputPath": path}, 100, "", nil
		}
		s.Recording, s.Paused = false, false
		return map[string]any{"outputPath": path}, 100, "", []any{recordEvent("OBS_WEBSOCKET_OUTPUT_STOPPED", path)}
	}
	return nil, 204, "Unknown request type.", nil
}

// StopRecordingOutside stops the recording as a person in OBS would.
func (s *Server) StopRecordingOutside() {
	s.Lock()
	s.Recording, s.Paused = false, false
	sockets := slices.Clone(s.sockets)
	s.Unlock()
	for _, socket := range sockets {
		_ = wsjson.Write(context.Background(), socket, map[string]any{"op": 5, "d": recordEvent("OBS_WEBSOCKET_OUTPUT_STOPPED", "C:/Videos/manual.mkv")})
	}
}
