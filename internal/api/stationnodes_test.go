package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/penguin04172/rallypilot-fms/internal/stationnode"
)

// TestStationNodePairingHTTP verifies pairing, reconnect replacement, route validation, and revocation.
func TestStationNodePairingHTTP(t *testing.T) {
	harness := newHarness(t)
	harness.server.StationNodes = stationnode.NewHub(&stationnode.Store{Database: harness.server.Displays.Database}, nil, nil)
	client := harness.login(t, "root")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	endpoint := strings.Replace(harness.url, "http", "ws", 1) + "/api/v1/station-nodes/connect"
	socket, _, err := websocket.Dial(ctx, endpoint+"?code=ABCD", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	status, body := harness.do(t, client, "POST", "/api/v1/station-nodes/assign", `{"code":"ABCD","station":"R1","label":"紅 1 站位"}`)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	paired := readDisplayMessage(ctx, t, socket)
	token := paired["token"].(string)
	id := paired["nodeId"].(string)
	reconnected, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.CloseNow()
	if message := readDisplayMessage(ctx, t, socket); message["type"] != "replaced" {
		t.Fatal(message)
	}
	if _, _, err := socket.Read(ctx); err == nil {
		t.Fatal("replaced connection stayed open")
	}
	for _, request := range []struct{ method, path, body string }{
		{"POST", "/assign", `{"station":"R1"}`},
		{"POST", "/assign", `{"code":"EFGH","id":"unexpected","station":"R1"}`},
		{"PUT", "/" + id, `{"code":"EFGH","station":"R1"}`},
	} {
		if status, _ := harness.do(t, client, request.method, "/api/v1/station-nodes"+request.path, request.body); status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
			t.Fatalf("invalid route input accepted: %d", status)
		}
	}

	if status, body := harness.do(t, client, "PUT", "/api/v1/station-nodes/"+id, `{"station":"B2","label":"藍 2"}`); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if message := readDisplayMessage(ctx, t, reconnected); message["type"] != "assigned" || message["station"] != "B2" {
		t.Fatal(message)
	}
	if status, _ := harness.do(t, client, "DELETE", "/api/v1/station-nodes/"+id, ""); status != 204 {
		t.Fatal(status)
	}
	if message := readDisplayMessage(ctx, t, reconnected); message["type"] != "revoked" {
		t.Fatal(message)
	}
	if _, _, err := reconnected.Read(ctx); err == nil {
		t.Fatal("revoked connection stayed open")
	}
	_, response, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}})
	if err == nil || response == nil || response.StatusCode != 401 {
		t.Fatalf("unknown token: %v %v", response, err)
	}
	for _, entry := range []struct{ method, path, body string }{{"GET", "", ""}, {"POST", "/assign", `{}`}, {"PUT", "/node", `{}`}, {"DELETE", "/node", ""}, {"POST", "/node/identify", ""}} {
		if status, _ := harness.do(t, http.DefaultClient, entry.method, "/api/v1/station-nodes"+entry.path, entry.body); status != 401 {
			t.Fatal(status)
		}
		referee := harness.login(t, "referee")
		if status, _ := harness.do(t, referee, entry.method, "/api/v1/station-nodes"+entry.path, entry.body); status != 403 {
			t.Fatal(status)
		}
	}
	if status, _ := harness.do(t, http.DefaultClient, "GET", "/api/v1/station-nodes/connect?code=AB0D", ""); status != 422 {
		t.Fatal(status)
	}
}
