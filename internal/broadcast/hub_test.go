package broadcast

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestStateSnapshotsAndUpdates(t *testing.T) {
	hub := NewHub()
	value := 1
	failed := false
	hub.AddState("state", func(ctx context.Context) (any, error) {
		if failed {
			return nil, errors.New("failed")
		}
		return value, nil
	})
	subscription := hub.Subscribe([]Topic{"state"})
	defer subscription.Close()
	initial := <-subscription.Messages()
	if string(initial.Data) != "1" || initial.Seq != 1 {
		t.Fatalf("initial: %+v", initial)
	}
	hub.Notify("state")
	select {
	case frame := <-subscription.Messages():
		t.Fatalf("duplicate: %+v", frame)
	default:
	}
	for value = 2; value <= 4; value++ {
		hub.Notify("state")
		frame := <-subscription.Messages()
		if frame.Seq != uint64(value) {
			t.Fatalf("sequence: %+v", frame)
		}
	}
	failed = true
	hub.Notify("state")
	late := hub.Subscribe([]Topic{"state"})
	defer late.Close()
	if frame := <-late.Messages(); string(frame.Data) != "4" || frame.Seq != 4 {
		t.Fatalf("retained: %+v", frame)
	}
}

func TestEventsAndOverflow(t *testing.T) {
	hub := NewHub()
	hub.AddEvent("sound")
	hub.Emit("sound", "old")
	subscription := hub.Subscribe([]Topic{"sound"})
	select {
	case frame := <-subscription.Messages():
		t.Fatalf("replayed event: %+v", frame)
	default:
	}
	for i := 0; i < 65; i++ {
		hub.Emit("sound", i)
	}
	count := 0
	for range subscription.Messages() {
		count++
	}
	if count != 64 {
		t.Fatalf("buffered %d", count)
	}
	subscription.Close()
}

func TestProducerDoesNotLockOtherTopics(t *testing.T) {
	hub := NewHub()
	hub.AddState("slow", func(ctx context.Context) (any, error) { return 0, nil })
	entered := make(chan struct{})
	release := make(chan struct{})
	hub.lookup("slow").producer = func(ctx context.Context) (any, error) { close(entered); <-release; return 1, nil }
	finished := make(chan struct{})
	go func() { hub.Notify("slow"); close(finished) }()
	<-entered
	hub.AddEvent("event")
	subscription := hub.Subscribe([]Topic{"event"})
	hub.Emit("event", 1)
	<-subscription.Messages()
	close(release)
	<-finished
	subscription.Close()
}

func TestConcurrentNotificationsStayOrdered(t *testing.T) {
	hub := NewHub()
	value := 0
	hub.AddState("counter", func(ctx context.Context) (any, error) { value++; return value, nil })
	subscription := hub.Subscribe([]Topic{"counter"})
	defer subscription.Close()
	finished := make(chan struct{}, 20)
	for i := 0; i < 20; i++ {
		go func() { hub.Notify("counter"); finished <- struct{}{} }()
	}
	for i := 0; i < 20; i++ {
		<-finished
	}
	for i := 1; i <= 21; i++ {
		frame := <-subscription.Messages()
		var content int
		if err := json.Unmarshal(frame.Data, &content); err != nil {
			t.Fatal(err)
		}
		if frame.Seq != uint64(i) || content != i {
			t.Fatalf("out of order: %+v", frame)
		}
	}
}
