// Command teamsign-sim stands in for one team sign's agent, so pairing, station
// assignment, the stop buttons and the match sound controls can be tried
// without a ReallyBox. It prints what FMS sends, keeps the volume and match sound
// switch FMS sets, and reads commands from its prompt:
//
//	estop / estop off   press or release the E-stop
//	astop / astop off   press or release the A-stop
//	board on / off      plug the button board in or out
//	restart             reconnect as a restarted agent
//	show                print the sign's state
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/teamsign"
	"github.com/penguin04172/rallypilot-fms/internal/teamsign/agentsim"
)

func main() {
	fms := flag.String("fms", "http://127.0.0.1:8080", "FMS address")
	code := flag.String("code", "PQRS", "pairing code to show; 4 of ABCDEFGHJKLMNPQRSTUVWXYZ23456789")
	device := flag.String("device", "sim-board", "device id the hello reports")
	flag.Parse()
	normalized, err := teamsign.NormalizeCode(*code)
	if err != nil {
		fmt.Fprintln(os.Stderr, "the pairing code must be 4 letters and digits without 0, O, 1 or I")
		os.Exit(1)
	}

	agent := &agentsim.Agent{
		FMS: *fms, Code: normalized, DeviceID: *device, Hostname: *device,
		Buttons: teamsign.Buttons{Connected: true},
		Sound:   teamsign.Sound{Enabled: true, Volume: 80},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go agent.Run(ctx)
	fmt.Printf("team sign %s: pairing code %s, connecting to %s\n", *device, normalized, *fms)

	go func() {
		printed := 0
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			agent.Lock()
			received := agent.Received[printed:]
			printed = len(agent.Received)
			agent.Unlock()
			for _, message := range received {
				if message["type"] == "paired" {
					message = map[string]any{"type": "paired", "signId": message["signId"], "token": "(kept)"}
				}
				fmt.Printf("%s FMS → %v\n", time.Now().Format("15:04:05"), message)
			}
		}
	}()

	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		command := strings.TrimSpace(lines.Text())
		agent.Lock()
		switch command {
		case "estop":
			if !agent.Buttons.EStopPressed {
				agent.Buttons.EStopPresses++
			}
			agent.Buttons.EStopPressed = true
		case "estop off":
			agent.Buttons.EStopPressed = false
		case "astop":
			if !agent.Buttons.AStopPressed {
				agent.Buttons.AStopPresses++
			}
			agent.Buttons.AStopPressed = true
		case "astop off":
			agent.Buttons.AStopPressed = false
		case "board on":
			agent.Buttons.Connected = true
		case "board off":
			agent.Buttons.Connected = false
		}
		agent.Unlock()
		switch command {
		case "restart":
			agent.Restart()
		case "show", "":
		default:
			if !strings.HasPrefix(command, "estop") && !strings.HasPrefix(command, "astop") && !strings.HasPrefix(command, "board") {
				fmt.Println("commands: estop, estop off, astop, astop off, board on, board off, restart, show")
				continue
			}
		}
		agent.Lock()
		fmt.Printf("buttons %+v sound %+v\n", agent.Buttons, agent.Sound)
		agent.Unlock()
		fmt.Println(agent.Summary())
	}
	// Without a prompt, as when started in the background, the sign keeps running.
	<-ctx.Done()
}
