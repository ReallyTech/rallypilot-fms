package obsws_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/obsws"
	"github.com/penguin04172/rallypilot-fms/internal/obsws/fakeobs"
)

func TestDialAuthenticatesAndCalls(t *testing.T) {
	obs := fakeobs.Start()
	defer obs.Close()
	obs.Password = "field-pass"
	host, port := obs.Address()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := obsws.Dial(ctx, host, port, "wrong"); !errors.Is(err, obsws.ErrAuthentication) {
		t.Fatalf("wrong password: %v", err)
	}
	client, err := obsws.Dial(ctx, host, port, "field-pass")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if client.Version != "5.5.0" || client.LocalIP != "127.0.0.1" {
		t.Fatalf("version %q, local IP %q", client.Version, client.LocalIP)
	}
	var video fakeobs.Video
	if err := client.Call(ctx, "GetVideoSettings", nil, &video); err != nil || video.BaseWidth != 1280 {
		t.Fatalf("video %+v, %v", video, err)
	}
	if err := client.Call(ctx, "StartRecord", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(ctx, "StartRecord", nil, nil); !obsws.HasCode(err, obsws.CodeOutputRunning) {
		t.Fatalf("second start: %v", err)
	}
	select {
	case event := <-client.Events():
		if event.Type != "RecordStateChanged" {
			t.Fatalf("event %+v", event)
		}
	case <-ctx.Done():
		t.Fatal("no record event")
	}
	obs.DropConnections()
	select {
	case <-client.Done():
	case <-ctx.Done():
		t.Fatal("drop not noticed")
	}
	if err := client.Call(ctx, "GetVersion", nil, nil); !errors.Is(err, obsws.ErrClosed) {
		t.Fatalf("call after drop: %v", err)
	}
}

func TestDialWithoutPassword(t *testing.T) {
	obs := fakeobs.Start()
	defer obs.Close()
	host, port := obs.Address()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := obsws.Dial(ctx, host, port, "")
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
}
