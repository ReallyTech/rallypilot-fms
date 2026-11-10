// Command scoreboard-sim serves a fake Scoreboard site for trying uploads by hand.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/publish/scoreboard/scoreboardsim"
	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

func main() {
	address := flag.String("addr", "127.0.0.1:3020", "Listen address")
	eventKey := flag.String("event", "2026test", "Event key")
	keyID := flag.String("key-id", "fms", "Key ID")
	secret := flag.String("secret", "", "Signing secret (required)")
	season := flag.String("season", "frc2026", "Season ID")
	control := flag.String("control", "", "Optional control listen address")
	controlAny := flag.Bool("control-any", false, "Allow unauthenticated non-loopback controls")
	flag.Parse()
	if *secret == "" {
		log.Fatal("-secret is required")
	}
	kind := "official"
	if *season != "frc2026" {
		kind = "custom"
	}
	simulator := scoreboardsim.New(scoreboardsim.Options{EventKey: *eventKey, KeyID: *keyID, Secret: *secret, SeasonID: *season, SeasonKind: kind})
	if _, err := simcontrol.Start(*control, *controlAny, simulator.ControlHandler()); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *address, Handler: simulator, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("Scoreboard simulator listening on %s", *address)
	log.Fatal(server.ListenAndServe())
}
