package nexus_test

import (
	"context"
	"errors"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/nexus"
	"github.com/penguin04172/rallypilot-fms/internal/nexus/fakenexus"
)

func TestClientReadsStatusAndPits(t *testing.T) {
	site := fakenexus.Start("2026demo")
	defer site.Close()
	queuing := "Qualification 3"
	site.Status.NowQueuing = &queuing
	site.Status.Matches = []nexus.Match{{Label: "Practice 1", RedTeams: []*string{fakenexus.Team(254), nil, nil}}}
	site.Pits["254"] = "A1"
	client := nexus.NewClient(site.URL(), nil)
	ctx := context.Background()

	status, err := client.EventStatus(ctx, "2026demo", "fake-api-key")
	if err != nil || *status.NowQueuing != "Qualification 3" || *status.Matches[0].RedTeams[0] != "254" || status.Matches[0].RedTeams[1] != nil {
		t.Fatalf("status %+v, %v", status, err)
	}
	pits, err := client.Pits(ctx, "2026demo", "fake-api-key")
	if err != nil || pits["254"] != "A1" {
		t.Fatalf("pits %v, %v", pits, err)
	}
	if _, err := client.EventStatus(ctx, "2026demo", "wrong"); !errors.Is(err, nexus.ErrKey) {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := client.EventStatus(ctx, "2026nope", "fake-api-key"); !errors.Is(err, nexus.ErrEventNotFound) {
		t.Fatalf("unknown event: %v", err)
	}
}

func TestClientSendsAutoQueueEvents(t *testing.T) {
	site := fakenexus.Start("2026demo")
	defer site.Close()
	client := nexus.NewClient(site.URL(), nil)
	ctx := context.Background()
	reply, err := client.AutoQueue(ctx, "2026demo", "fake-auto-queue-key", nexus.AutoQueueEvent{
		Event: nexus.EventPostScores, Match: "Qualification 3", MatchNumber: 3, Winner: "red",
	})
	if err != nil || reply != "Updated queuing status" {
		t.Fatalf("reply %q, %v", reply, err)
	}
	if _, err := client.AutoQueue(ctx, "2026demo", "wrong", nexus.AutoQueueEvent{Event: nexus.EventBreakEnd}); !errors.Is(err, nexus.ErrKey) {
		t.Fatalf("wrong key: %v", err)
	}
	if events := site.Events(); len(events) != 1 || events[0].Winner != "red" {
		t.Fatalf("events %+v", events)
	}
}
