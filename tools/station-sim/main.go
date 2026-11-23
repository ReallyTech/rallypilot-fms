// station-sim stands in for an RK station screen and its USB button box.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
	"github.com/penguin04172/rallypilot-fms/internal/stationnode"
)

func main() {
	server := flag.String("server", "http://127.0.0.1:8090", "FMS URL")
	tokenFile := flag.String("token-file", "station.token", "saved node token")
	control := flag.String("control", "", "Optional control address")
	controlAny := flag.Bool("control-any", false, "Allow non-loopback controls")
	flag.Parse()
	faults := newStationFaults()
	if _, err := simcontrol.Start(*control, *controlAny, faults.handler()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	keys := make(chan byte, 16)
	go func() {
		reader := bufio.NewReader(os.Stdin)
		for {
			key, err := reader.ReadByte()
			if err != nil {
				return
			}
			keys <- key
		}
	}()
	saved, _ := os.ReadFile(*tokenFile)
	token := strings.TrimSpace(string(saved))
	buttons := stationnode.Buttons{Connected: true}
	var sequence uint32
	for {
		faults.mutex.Lock()
		disconnected := faults.disconnected
		faults.mutex.Unlock()
		if disconnected {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		endpoint := "ws" + strings.TrimPrefix(strings.TrimRight(*server, "/"), "http") + "/api/v1/station-nodes/connect"
		headers := http.Header{}
		if token != "" {
			headers.Set("Authorization", "Bearer "+token)
		} else {
			const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
			random := make([]byte, 4)
			if _, err := rand.Read(random); err != nil {
				panic(err)
			}
			for index := range random {
				random[index] = alphabet[int(random[index])%len(alphabet)]
			}
			code := string(random)
			endpoint += "?code=" + code
			fmt.Println("pairing code:", code)
		}
		socket, response, err := websocket.Dial(context.Background(), endpoint, &websocket.DialOptions{HTTPHeader: headers})
		if err != nil {
			if response != nil && response.StatusCode == 401 {
				token = ""
				_ = os.Remove(*tokenFile)
			}
			fmt.Println("connection failed:", err)
			select {
			case key := <-keys:
				if key == 'q' {
					return
				}
			case <-time.After(2 * time.Second):
			}
			continue
		}
		faults.mutex.Lock()
		faults.socket = socket
		faults.connected = true
		if faults.disconnected {
			socket.CloseNow()
		}
		faults.mutex.Unlock()
		ctx, cancel := context.WithCancel(context.Background())
		messages := make(chan stationnode.Message, 16)
		go func() {
			defer cancel()
			for {
				_, data, err := socket.Read(ctx)
				if err != nil {
					return
				}
				var message stationnode.Message
				if json.Unmarshal(data, &message) != nil {
					return
				}
				select {
				case messages <- message:
				case <-ctx.Done():
					return
				}
			}
		}()
		ticker := time.NewTicker(50 * time.Millisecond)
		station := ""
		previous := ""
		drop := false
		quit := false
	connected:
		for {
			select {
			case <-ctx.Done():
				break connected
			case key := <-keys:
				faults.mutex.Lock()
				buttons = faults.buttons
				switch key {
				case 'e':
					buttons.EStopPressed = !buttons.EStopPressed
					if buttons.EStopPressed {
						buttons.EStopPresses++
					}
				case 'a':
					buttons.AStopPressed = !buttons.AStopPressed
					if buttons.AStopPressed {
						buttons.AStopPresses++
					}
				case 'p':
					buttons.Connected = !buttons.Connected
				case 'd':
					faults.mutex.Unlock()
					drop = true
					break connected
				case 'q':
					faults.mutex.Unlock()
					quit = true
					break connected
				}
				faults.buttons = buttons
				faults.mutex.Unlock()
			case message := <-messages:
				switch message.Type {
				case "paired":
					token = message.Token
					station = message.Station
					if err := os.WriteFile(*tokenFile, []byte(token+"\n"), 0600); err != nil {
						fmt.Println(err)
					}
				case "assigned":
					station = message.Station
				case "replaced":
					// Keep the token when another connection replaces this socket.
				case "revoked":
					token = ""
					_ = os.Remove(*tokenFile)
					break connected
				case "identify":
					fmt.Println("***", station, "***")
				case "state":
					station = message.Station
					if message.Snapshot != nil {
						team := 0
						for _, entry := range message.Snapshot.Stations {
							if entry.Station == station {
								team = entry.Team
							}
						}
						text := fmt.Sprintf("%s team %d match %d %s", station, team, message.Snapshot.MatchNumber, message.Snapshot.State)
						if text != previous {
							fmt.Println(text)
							previous = text
						}
					}
				}
			case <-ticker.C:
				faults.mutex.Lock()
				faults.station = station
				silent := faults.silent
				buttons = faults.buttons
				faults.mutex.Unlock()
				if silent {
					continue
				}
				if token == "" {
					continue
				}
				sequence++
				data, _ := json.Marshal(stationnode.Report{
					Type: "report", Seq: sequence, Buttons: buttons, Software: "station-sim-v1",
				})
				writeCtx, stop := context.WithTimeout(ctx, time.Second)
				err := socket.Write(writeCtx, websocket.MessageText, data)
				stop()
				if err != nil {
					break connected
				}
			}
		}
		ticker.Stop()
		cancel()
		socket.CloseNow()
		faults.mutex.Lock()
		faults.connected = false
		faults.socket = nil
		faults.mutex.Unlock()
		if quit {
			return
		}
		if drop {
			time.Sleep(2 * time.Second)
		} else {
			time.Sleep(time.Second)
		}
	}
}
