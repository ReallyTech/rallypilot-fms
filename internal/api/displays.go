package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/displays"
	"github.com/penguin04172/rallypilot-fms/internal/results"
)

type displayConnection struct {
	Token       string           `json:"token"`
	ID          string           `json:"id"`
	Code        string           `json:"code"`
	IP          string           `json:"ip"`
	UserAgent   string           `json:"userAgent"`
	Config      displays.Display `json:"config"`
	ConnectedAt time.Time        `json:"connectedAt"`
	LastSeen    time.Time        `json:"lastSeen"`
	Width       int              `json:"width"`
	Height      int              `json:"height"`
	Online      bool             `json:"online"`
	send        chan any
}

// routeDisplays keeps connection state scoped to this HTTP handler.
func (server *Server) routeDisplays(mux *http.ServeMux) {
	database, ok := server.DB.(*sql.DB)
	if !ok {
		return
	}
	store := displays.Store{Database: database}
	mux.HandleFunc("GET /api/v1/displays/results/{key}", func(w http.ResponseWriter, r *http.Request) {
		result, err := server.Results.Official(r.Context(), r.PathValue("key"))
		if err != nil {
			server.writeDomainError(w, "display result", err)
			return
		}
		if result == nil || !result.Posted() {
			writeProblem(w, 404, "not-found", "尚未公布成績")
			return
		}
		rules, err := results.LoadRules(r.Context(), database)
		if err != nil {
			server.writeDomainError(w, "display rules", err)
			return
		}
		totals, err := rules.Totals(result.Doc)
		if err != nil {
			server.writeDomainError(w, "display totals", err)
			return
		}
		changes, err := store.RankChanges(r.Context(), result, rules)
		if err != nil {
			server.writeDomainError(w, "rank changes", err)
			return
		}
		writeJSON(w, 200, map[string]any{"result": result, "totals": totals, "rankChanges": changes})
	})
	var mutex sync.Mutex
	connections := map[string]*displayConnection{}
	push := func(id string, message any) {
		for _, connection := range connections {
			if connection.ID == id && connection.Online {
				select {
				case connection.send <- message:
				default:
				}
			}
		}
	}
	roles := []auth.Role{auth.RoleAdmin, auth.RoleFTA, auth.RoleScorekeeper}
	fail := func(w http.ResponseWriter, err error) {
		if errors.Is(err, displays.ErrInvalid) {
			writeProblem(w, 422, "invalid-display", err.Error())
		} else {
			server.internalError(w, "displays", err)
		}
	}
	mux.HandleFunc("GET /api/v1/displays", server.requireRole(func(w http.ResponseWriter, r *http.Request, _ auth.User) {
		list, err := store.List(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		mutex.Lock()
		defer mutex.Unlock()
		groups := map[string][]displayConnection{}
		for _, connection := range connections {
			groups[connection.IP] = append(groups[connection.IP], *connection)
		}
		writeJSON(w, 200, map[string]any{"displays": list, "groups": groups})
	}, roles...))
	save := func(w http.ResponseWriter, r *http.Request, user auth.User) {
		var display displays.Display
		if !decodeJSON(w, r, &display) {
			return
		}
		if id := r.PathValue("id"); id != "" {
			display.ID = id
		}
		if err := store.Save(r.Context(), display); err != nil {
			fail(w, err)
			return
		}
		mutex.Lock()
		push(display.ID, map[string]any{"type": "config", "display": display})
		mutex.Unlock()
		server.audit(r, user.Username, "display.saved", display.ID)
		writeJSON(w, 200, display)
	}
	mux.HandleFunc("POST /api/v1/displays", server.requireRole(save, roles...))
	mux.HandleFunc("PUT /api/v1/displays/{id}", server.requireRole(save, roles...))
	mux.HandleFunc("DELETE /api/v1/displays/{id}", server.requireRole(func(w http.ResponseWriter, r *http.Request, user auth.User) {
		if err := store.Delete(r.Context(), r.PathValue("id")); err != nil {
			fail(w, err)
			return
		}
		server.audit(r, user.Username, "display.deleted", r.PathValue("id"))
		w.WriteHeader(204)
	}, roles...))
	for _, command := range []string{"reload", "identify"} {
		mux.HandleFunc("POST /api/v1/displays/{id}/"+command, server.requireRole(func(w http.ResponseWriter, r *http.Request, user auth.User) {
			mutex.Lock()
			push(r.PathValue("id"), map[string]string{"type": command})
			mutex.Unlock()
			server.audit(r, user.Username, "display."+command, r.PathValue("id"))
			w.WriteHeader(204)
		}, roles...))
	}
	assign := func(w http.ResponseWriter, r *http.Request, user auth.User) {
		var body struct {
			Code    string           `json:"code"`
			Token   string           `json:"token"`
			Display displays.Display `json:"display"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		mutex.Lock()
		defer mutex.Unlock()
		targets := []*displayConnection{}
		for _, connection := range connections {
			if connection.Online && ((body.Code != "" && connection.Code == body.Code) || (body.Token != "" && connection.Token == body.Token)) {
				targets = append(targets, connection)
			}
		}
		if len(targets) == 0 {
			fail(w, displays.ErrInvalid)
			return
		}
		display, err := store.Resolve(r.Context(), body.Display)
		if err != nil {
			fail(w, err)
			return
		}
		for _, connection := range targets {
			connection.ID = display.ID
			connection.Config = display
			select {
			case connection.send <- map[string]any{"type": "pair", "display": display}:
			default:
			}
		}
		server.audit(r, user.Username, "display.assigned", display.ID)
		writeJSON(w, 200, display)
	}
	mux.HandleFunc("POST /api/v1/displays/assign", server.requireRole(assign, roles...))
	mux.HandleFunc("POST /api/v1/displays/adopt", server.requireRole(assign, roles...))
	mux.HandleFunc("GET /api/v1/displays/connect", func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			writeProblem(w, 426, "websocket-required", "需要 WebSocket 連線")
			return
		}
		query := r.URL.Query()
		display := displays.Display{ID: query.Get("id"), Type: query.Get("type"), Params: map[string]string{}}
		for name, values := range query {
			if name != "id" && name != "type" && name != "code" {
				display.Params[name] = values[0]
			}
		}
		if display.ID != "" {
			saved, err := store.Resolve(r.Context(), display)
			if err != nil {
				fail(w, err)
				return
			}
			display = saved
		} else if display.Type != "" {
			candidate := display
			candidate.ID = "temporary"
			if err := displays.Validate(candidate); err != nil {
				fail(w, err)
				return
			}
		}
		code := query.Get("code")
		if code != "" && !regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}$`).MatchString(code) {
			fail(w, displays.ErrInvalid)
			return
		}
		mutex.Lock()
		online, device := 0, 0
		for _, connection := range connections {
			if connection.Online {
				online++
				if connection.IP == remoteHost(r) {
					device++
				}
			}
		}
		if online >= 256 || device >= 16 {
			mutex.Unlock()
			writeProblem(w, 429, "connection-limit", "顯示器連線過多")
			return
		}
		// Keep offline diagnostics bounded without deleting persistent identities.
		if len(connections) >= 512 {
			for token, previous := range connections {
				if !previous.Online {
					delete(connections, token)
					break
				}
			}
		}
		random := make([]byte, 16)
		_, _ = rand.Read(random)
		token := hex.EncodeToString(random)
		connection := &displayConnection{Token: token, ID: display.ID, Code: code, IP: remoteHost(r), UserAgent: r.UserAgent(), Config: display, ConnectedAt: time.Now(), LastSeen: time.Now(), Online: true, send: make(chan any, 16)}
		connections[token] = connection
		mutex.Unlock()
		defer func() { mutex.Lock(); connection.Online = false; connection.LastSeen = time.Now(); mutex.Unlock() }()
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		socket.SetReadLimit(1024)
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go func() {
			defer cancel()
			for {
				_, data, err := socket.Read(ctx)
				if err != nil {
					return
				}
				var viewport struct {
					Width  int
					Height int
				}
				if json.Unmarshal(data, &viewport) == nil {
					mutex.Lock()
					connection.LastSeen = time.Now()
					if viewport.Width > 0 && viewport.Width <= 16384 && viewport.Height > 0 && viewport.Height <= 16384 {
						connection.Width = viewport.Width
						connection.Height = viewport.Height
					}
					mutex.Unlock()
				}
			}
		}()
		connection.send <- map[string]any{"type": "config", "display": display, "ip": connection.IP}
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			var message any
			select {
			case <-ctx.Done():
				return
			case message = <-connection.send:
			case <-ticker.C:
				message = map[string]string{"type": "heartbeat"}
			}
			writeCtx, stop := context.WithTimeout(ctx, 5*time.Second)
			data, _ := json.Marshal(message)
			err = socket.Write(writeCtx, websocket.MessageText, data)
			stop()
			if err != nil {
				return
			}
		}
	})
	rootName := server.StaticDir
	if rootName == "" {
		rootName = "static"
	}
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		root, err := os.OpenRoot(rootName)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		name := strings.TrimPrefix(r.URL.Path, "/static/")
		file, err := root.Open(name)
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
	})
	mux.HandleFunc("GET /api/v1/static/sponsors", func(w http.ResponseWriter, r *http.Request) {
		names := []string{}
		entries, _ := os.ReadDir(filepath.Join(rootName, "sponsors"))
		for _, entry := range entries {
			extension := strings.ToLower(filepath.Ext(entry.Name()))
			if !entry.IsDir() && (extension == ".png" || extension == ".jpg" || extension == ".jpeg" || extension == ".webp" || extension == ".gif") {
				names = append(names, entry.Name())
			}
		}
		writeJSON(w, 200, map[string]any{"sponsors": names})
	})
}
