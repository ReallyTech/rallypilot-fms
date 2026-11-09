package api

import (
	"context"
	"encoding/json"
	"github.com/coder/websocket"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDisplayAssignAndConfigPush(t *testing.T) {
	harness := newHarness(t)
	client := harness.login(t, "root")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, strings.Replace(harness.url, "http", "ws", 1)+"/api/v1/displays/connect?code=ABCD", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	read := func() map[string]any {
		_, data, err := socket.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var message map[string]any
		if err = json.Unmarshal(data, &message); err != nil {
			t.Fatal(err)
		}
		return message
	}
	read()
	status, body := harness.do(t, client, "POST", "/api/v1/displays/assign", `{"code":"ABCD","display":{"id":"pit-1","type":"audience","params":{}}}`)
	if status != 200 {
		t.Fatalf("assign %d %s", status, body)
	}
	if message := read(); message["type"] != "pair" {
		t.Fatalf("pair %+v", message)
	}
	status, body = harness.do(t, client, "PUT", "/api/v1/displays/pit-1", `{"id":"pit-1","type":"wall","params":{}}`)
	if status != 200 {
		t.Fatalf("update %d %s", status, body)
	}
	if message := read(); message["type"] != "config" {
		t.Fatalf("config %+v", message)
	}
	status, _ = harness.do(t, http.DefaultClient, "GET", "/api/v1/displays", "")
	if status != 401 {
		t.Fatalf("anonymous list %d", status)
	}
}
func TestDisplayURLHealing(t *testing.T) {
	harness := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, strings.Replace(harness.url, "http", "ws", 1)+"/api/v1/displays/connect?id=obs-1&type=audience&background=00ff00", nil)
	if err != nil {
		t.Fatal(err)
	}
	socket.CloseNow()
	client := harness.login(t, "root")
	status, body := harness.do(t, client, "GET", "/api/v1/displays", "")
	if status != 200 || !strings.Contains(body, "obs-1") {
		t.Fatalf("healing %d %s", status, body)
	}
	status, _ = harness.do(t, client, "POST", "/api/v1/displays", `{"id":"BAD","type":"wall","params":{}}`)
	if status != 422 {
		t.Fatalf("validation %d", status)
	}
}

func TestDisplayPermissionsAndStaticIsolation(t *testing.T) {
	harness := newHarness(t)
	referee := harness.login(t, "referee")
	status, _ := harness.do(t, referee, "POST", "/api/v1/displays", `{"id":"pit-1","type":"audience","params":{}}`)
	if status != 403 {
		t.Fatalf("referee mutation: %d", status)
	}
	status, _ = harness.do(t, http.DefaultClient, "GET", "/static/", "")
	if status != 404 {
		t.Fatalf("directory listing: %d", status)
	}
	status, _ = harness.do(t, http.DefaultClient, "GET", "/api/v1/static/sponsors", "")
	if status != 200 {
		t.Fatalf("missing sponsors directory: %d", status)
	}
}
