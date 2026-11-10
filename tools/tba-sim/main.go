// Command tba-sim serves a stand-in for The Blue Alliance for trying uploads and
// team imports by hand.
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
	"github.com/penguin04172/rallypilot-fms/internal/tbasim"
)

type responseLog struct {
	http.ResponseWriter
	status int
}

func (response *responseLog) WriteHeader(status int) {
	response.status = status
	response.ResponseWriter.WriteHeader(status)
}
func main() {
	address := flag.String("addr", "127.0.0.1:8095", "Listen address")
	event := flag.String("event", "2026test", "Event code")
	authID := flag.String("auth-id", "", "Trusted auth ID")
	secret := flag.String("auth-secret", "", "Trusted auth secret")
	readKey := flag.String("read-key", "", "Read API key")
	sampleTeams := flag.Bool("sample-teams", true, "serve a few sample teams on the read API")
	control := flag.String("control", "", "Optional control listen address")
	controlAny := flag.Bool("control-any", false, "Allow unauthenticated non-loopback controls")
	flag.Parse()
	simulator := tbasim.New(tbasim.Options{EventCode: *event, AuthID: *authID, AuthSecret: *secret, ReadKey: *readKey})
	if _, err := simcontrol.Start(*control, *controlAny, simulator.ControlHandler()); err != nil {
		log.Fatal(err)
	}
	if *sampleTeams {
		// Made-up teams, so trying the import needs no real TBA data.
		for _, team := range []tbasim.TeamRecord{
			{Number: 254, Nickname: "Sample Robotics", Name: "Sample Sponsor / Sample High School",
				City: "Taipei", Country: "Taiwan", RookieYear: 1999, RobotName: "Sampler", RobotYear: 2026},
			{Number: 1678, Nickname: "Demo Bots", Name: "Demo High School", City: "Taichung", Country: "Taiwan",
				RookieYear: 2005},
		} {
			team.AvatarPNG = tbasim.SamplePNG()
			simulator.AddTeam(team)
		}
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := &responseLog{ResponseWriter: w, status: 200}
		simulator.ServeHTTP(response, r)
		log.Printf("%s %s %d", r.Method, r.URL.Path, response.status)
	})
	log.Fatal(http.ListenAndServe(*address, handler))
}
