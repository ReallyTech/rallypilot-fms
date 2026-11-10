// Command ds-sim simulates Driver Stations so the field can run without robots.
//
//	go run ./tools/ds-sim -fms 127.0.0.1 -teams 254,1678,1114,971,118,2056
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"

	"github.com/penguin04172/rallypilot-fms/internal/ds"
	"github.com/penguin04172/rallypilot-fms/internal/ds/dssim"
	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

func main() {
	fms := flag.String("fms", "10.0.100.5", "FMS address")
	teams := flag.String("teams", "", "comma-separated team numbers")
	noRobot := flag.String("no-robot", "", "comma-separated teams whose robot stays disconnected")
	control := flag.String("control", "", "Optional control address")
	controlAny := flag.Bool("control-any", false, "Allow non-loopback controls")
	flag.Parse()

	teamNumbers, err := parseTeams(*teams)
	if err != nil || len(teamNumbers) == 0 {
		fmt.Fprintln(os.Stderr, "ds-sim: -teams needs one or more team numbers")
		flag.Usage()
		os.Exit(2)
	}
	disconnected, err := parseTeams(*noRobot)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ds-sim: invalid -no-robot:", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	tcpAddr := net.JoinHostPort(*fms, strconv.Itoa(ds.DefaultTCPPort))
	statusAddr := net.JoinHostPort(*fms, strconv.Itoa(ds.DefaultStatusPort))

	var wg sync.WaitGroup
	var simulators []*dssim.Sim
	for _, team := range teamNumbers {
		sim := dssim.New(dssim.Config{Team: team, TCPAddr: tcpAddr, StatusAddr: statusAddr})
		for _, other := range disconnected {
			if other == team {
				sim.SetRobotLinked(false)
			}
		}
		simulators = append(simulators, sim)
		sim.OnChange(func(c dssim.Control) {
			log.Printf("team %-5d enabled=%-5v auto=%-5v estop=%-5v astop=%-5v remaining=%ds",
				team, c.Enabled, c.Auto, c.EStop, c.AStop, c.SecondsRemaining)
		})
		wg.Go(func() { sim.Run(ctx) })
	}
	if _, err := simcontrol.Start(*control, *controlAny, dssim.ControlHandler(simulators)); err != nil {
		log.Fatal(err)
	}
	log.Printf("simulating %d driver stations against %s", len(teamNumbers), *fms)
	wg.Wait()
}

func parseTeams(text string) ([]int, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var teams []int
	for _, part := range strings.Split(text, ",") {
		bounds := strings.Split(strings.TrimSpace(part), "-")
		if len(bounds) == 2 {
			first, err := strconv.Atoi(bounds[0])
			if err != nil {
				return nil, err
			}
			last, err := strconv.Atoi(bounds[1])
			if err != nil || first < 1 || last < first || last > 65535 {
				return nil, fmt.Errorf("invalid team range")
			}
			for team := first; team <= last; team++ {
				teams = append(teams, team)
			}
			continue
		}
		team, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}
		teams = append(teams, team)
	}
	return teams, nil
}
