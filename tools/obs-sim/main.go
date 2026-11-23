// Command obs-sim stands in for OBS Studio's WebSocket server, so automatic
// recording can be tried without OBS. It prints every request FMS makes.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/obsws/fakeobs"
)

func main() {
	address := flag.String("addr", "127.0.0.1:4455", "listen address")
	password := flag.String("password", "", "password OBS asks for; empty asks for none")
	cannotPause := flag.Bool("cannot-pause", false, "ignore pause requests, as OBS does when recording shares the streaming encoder")
	flag.Parse()

	server, err := fakeobs.Listen(*address)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer server.Close()
	server.Lock()
	server.Password = *password
	server.CannotPause = *cannotPause
	server.Unlock()
	fmt.Println("fake OBS listening on", *address)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	printed, program := 0, ""
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		server.Lock()
		calls := server.Calls[printed:]
		printed = len(server.Calls)
		changed := server.Program != program
		program = server.Program
		recording, paused := server.Recording, server.Paused
		server.Unlock()
		for _, call := range calls {
			switch call {
			case "GetVersion", "GetVideoSettings", "GetRecordStatus", "GetStreamStatus", "GetVirtualCamStatus", "GetRecordDirectory":
				// The regular status poll would drown everything else.
				continue
			}
			fmt.Printf("%s %s (recording %v, paused %v)\n", time.Now().Format("15:04:05.000"), call, recording, paused)
		}
		if changed {
			fmt.Printf("%s program scene: %s\n", time.Now().Format("15:04:05.000"), program)
		}
	}
}
