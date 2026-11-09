package main

import (
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/fieldnet/vh113sim"
)

func main() {
	address := flag.String("addr", "127.0.0.1:8082", "HTTP listen address")
	delay := flag.Duration("delay", 2*time.Second, "Configuration apply delay")
	password := flag.String("password", "", "Required bearer password")
	forceError := flag.Bool("error", false, "Report ERROR status")
	wrongSSID := flag.String("wrong-ssid", "", "Report this SSID for occupied stations")
	flag.Parse()
	simulator := vh113sim.New(vh113sim.Options{
		Delay:      *delay,
		Password:   *password,
		ForceError: *forceError,
		WrongSSID:  *wrongSSID,
		Log:        slog.Default(),
	})
	slog.Info("Access point simulator listening", "address", *address)
	if err := http.ListenAndServe(*address, simulator); err != nil {
		slog.Error("Simulator stopped", "error", err)
		os.Exit(1)
	}
}
