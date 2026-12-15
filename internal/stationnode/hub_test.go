package stationnode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func testHub(t *testing.T) *Hub {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return NewHub(&Store{Database: database}, nil, nil)
}

// TestPairHealthAndReplacement verifies pairing, stale button health, and station revocation.
func TestPairHealthAndReplacement(t *testing.T) {
	hub := testHub(t)
	ctx := context.Background()
	now := time.Unix(100, 0)
	hub.now = func() time.Time { return now }
	connection, err := hub.Connect(ctx, "", "ABCD", "local")
	if err != nil {
		t.Fatal(err)
	}
	node, err := hub.Change(ctx, "", "ABCD", "R1", "紅 1 站位")
	if err != nil {
		t.Fatal(err)
	}
	paired := <-connection.Messages()
	if len(paired.Token) != 64 || paired.NodeID != node.ID {
		t.Fatal(paired)
	}
	report := Report{Type: "report", Seq: 1, Buttons: Buttons{Connected: true, EStopPressed: true, EStopPresses: 3}}
	if err := hub.Report(connection, report); err != nil {
		t.Fatal(err)
	}
	if !hub.Buttons()[0].Healthy {
		t.Fatal("unhealthy")
	}
	if nodes, _, _ := hub.List(ctx); !nodes[0].Online {
		t.Fatal("reporting node listed offline")
	}
	now = now.Add(501 * time.Millisecond)
	buttons := hub.Buttons()[0]
	if buttons.Healthy || buttons.EStopPressed || buttons.EStopPresses != 3 {
		t.Fatal(buttons)
	}
	if nodes, _, _ := hub.List(ctx); nodes[0].Online {
		t.Fatal("silent node still listed online")
	}
	hub.Disconnect(connection)
	reconnected, err := hub.Connect(ctx, paired.Token, "", "local")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hub.Change(ctx, node.ID, "", "B2", "藍 2"); err != nil {
		t.Fatal(err)
	}
	if message := <-reconnected.Messages(); message.Station != "B2" {
		t.Fatal(message)
	}
	replacement, err := hub.Connect(ctx, "", "EFGH", "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hub.Change(ctx, "", "EFGH", "B2", ""); err != nil {
		t.Fatal(err)
	}
	if message := <-reconnected.Messages(); message.Type != "revoked" {
		t.Fatal(message)
	}
	if _, err := hub.Connect(ctx, paired.Token, "", "local"); err != ErrUnknown {
		t.Fatal(err)
	}
	message := <-replacement.Messages()
	if err := hub.Delete(ctx, message.NodeID); err != nil {
		t.Fatal(err)
	}
	if message := <-replacement.Messages(); message.Type != "revoked" {
		t.Fatal(message)
	}
}

// TestLimits verifies pending connection limits.
func TestLimits(t *testing.T) {
	for _, perIP := range []bool{true, false} {
		t.Run(fmt.Sprint(perIP), func(t *testing.T) {
			hub := testHub(t)
			limit := 32
			if perIP {
				limit = 4
			}
			for index := 0; index < limit; index++ {
				ip := fmt.Sprint(index)
				if perIP {
					ip = "same"
				}
				code := fmt.Sprintf("AA%c%c", 'A'+rune(index/8), 'A'+rune(index%8))
				if _, err := hub.Connect(context.Background(), "", code, ip); err != nil {
					t.Fatal(err)
				}
			}
			ip := "new"
			if perIP {
				ip = "same"
			}
			if _, err := hub.Connect(context.Background(), "", "ZZZZ", ip); err != ErrLimit {
				t.Fatal(err)
			}
		})
	}
}

// TestReportRate verifies the per-connection report rate limit.
func TestReportRate(t *testing.T) {
	hub := testHub(t)
	hub.now = func() time.Time { return time.Unix(100, 0) }
	connection, _ := hub.Connect(context.Background(), "", "ABCD", "local")
	if _, err := hub.Change(context.Background(), "", "ABCD", "R1", ""); err != nil {
		t.Fatal(err)
	}
	for index := 1; index <= 51; index++ {
		err := hub.Report(connection, Report{Type: "report", Seq: uint32(index)})
		if index <= 50 && err != nil {
			t.Fatal(err)
		}
		if index == 51 && err != ErrLimit {
			t.Fatal(err)
		}
	}
}

// TestSchemaMessages verifies message fields against the named schema definitions.
func TestSchemaMessages(t *testing.T) {
	data, err := os.ReadFile("../../api/station-node-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	type variant struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Const string   `json:"const"`
			Enum  []string `json:"enum"`
		} `json:"properties"`
	}
	var schema struct {
		Defs map[string]variant `json:"$defs"`
	}

	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{Message{Type: "paired", Token: "abc", NodeID: "123", Station: "R1"}, Message{Type: "identify"}, Report{Type: "report"}} {
		encoded, _ := json.Marshal(value)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		matched := false
		for _, variant := range schema.Defs {
			kind := variant.Properties["type"]
			accept := kind.Const == fields["type"]
			for _, option := range kind.Enum {
				accept = accept || option == fields["type"]
			}
			if accept {
				matched = true
				for _, required := range variant.Required {
					if _, ok := fields[required]; !ok {
						t.Errorf("missing %s", required)
					}
				}
			}
		}
		if !matched {
			t.Fatal(string(encoded))
		}
	}
}
