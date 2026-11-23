// Command nexus-sim stands in for Nexus for FRC, so AutoQueue, lineups and pit
// information can be tried without the real site. Start FMS with
// -nexus-url pointing here. It prints each AutoQueue event FMS sends.
//
// The event's matches, announcements and pits come from a JSON file, read again
// whenever it changes:
//
//	{"status": {"nowQueuing": "Qualification 3", "matches": [...], "announcements": [...]},
//	 "pits": {"254": "A1"}}
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/nexus"
	"github.com/penguin04172/rallypilot-fms/internal/nexus/fakenexus"
)

type stateFile struct {
	Status nexus.EventStatus `json:"status"`
	Pits   map[string]string `json:"pits"`
}

func main() {
	address := flag.String("addr", "127.0.0.1:8096", "listen address")
	eventCode := flag.String("event", "demo1234", "event code")
	apiKey := flag.String("api-key", "sim-api-key", "API key FMS must send")
	autoQueueKey := flag.String("auto-queue-key", "sim-auto-queue-key", "AutoQueue key the generate page hands out")
	statePath := flag.String("state", "", "JSON file with the event status and pits; empty serves an empty event")
	flag.Parse()

	server, err := fakenexus.Listen(*address, *eventCode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer server.Close()
	server.Lock()
	server.APIKey, server.AutoQueueKey = *apiKey, *autoQueueKey
	server.Unlock()
	fmt.Printf("fake Nexus for %s listening on http://%s\n", *eventCode, *address)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	var loadedAt time.Time
	printed := 0
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		if *statePath != "" {
			if info, err := os.Stat(*statePath); err == nil && info.ModTime() != loadedAt {
				loadedAt = info.ModTime()
				load(server, *statePath, *eventCode)
			}
		}
		events := server.Events()
		for _, event := range events[printed:] {
			text, _ := json.Marshal(event)
			fmt.Printf("%s AutoQueue %s\n", time.Now().Format("15:04:05.000"), text)
		}
		printed = len(events)
	}
}

func load(server *fakenexus.Server, path, eventCode string) {
	text, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read state:", err)
		return
	}
	var state stateFile
	if err := json.Unmarshal(text, &state); err != nil {
		fmt.Fprintln(os.Stderr, "state file:", err)
		return
	}
	state.Status.EventKey = eventCode
	state.Status.DataAsOfTime = time.Now().UnixMilli()
	if state.Status.Matches == nil {
		state.Status.Matches = []nexus.Match{}
	}
	if state.Pits == nil {
		state.Pits = map[string]string{}
	}
	server.Lock()
	server.Status, server.Pits = state.Status, state.Pits
	server.Unlock()
	fmt.Printf("%s loaded %d matches, %d announcements, %d pits\n",
		time.Now().Format("15:04:05.000"), len(state.Status.Matches), len(state.Status.Announcements), len(state.Pits))
}
