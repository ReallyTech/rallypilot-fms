package displays

import (
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/broadcast"
)

func TestIdleMatchTimeHasNoWallClock(t *testing.T) {
	service := &Broadcast{Arena: arena.New(slog.Default(), nil, nil, nil)}
	hub := broadcast.NewHub()
	hub.AddState(TopicMatchTime, service.matchTime)
	subscription := hub.Subscribe([]broadcast.Topic{TopicMatchTime})
	defer subscription.Close()
	first := <-subscription.Messages()
	var payload map[string]any
	if err := json.Unmarshal(first.Data, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload) != 3 || payload["serverTimeMs"] != nil {
		t.Fatalf("clock payload: %s", first.Data)
	}
	hub.Notify(TopicMatchTime)
	select {
	case frame := <-subscription.Messages():
		t.Fatalf("idle clock resent: %+v", frame)
	default:
	}
}
