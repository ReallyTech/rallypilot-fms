// Command rallypilot runs the RallyPilot field management system.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/allianceselect"
	"github.com/penguin04172/rallypilot-fms/internal/api"
	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/displays"
	"github.com/penguin04172/rallypilot-fms/internal/ds"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/fielddevices"
	"github.com/penguin04172/rallypilot-fms/internal/flow"
	"github.com/penguin04172/rallypilot-fms/internal/logfile"
	"github.com/penguin04172/rallypilot-fms/internal/nexus"
	"github.com/penguin04172/rallypilot-fms/internal/power"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
	"github.com/penguin04172/rallypilot-fms/internal/publish/scoreboard"
	"github.com/penguin04172/rallypilot-fms/internal/publish/tba"
	"github.com/penguin04172/rallypilot-fms/internal/recording"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
	"github.com/penguin04172/rallypilot-fms/internal/stationnode"
	"github.com/penguin04172/rallypilot-fms/internal/store"
	"github.com/penguin04172/rallypilot-fms/internal/tbaimport"
	"github.com/penguin04172/rallypilot-fms/internal/teamsign"
	"github.com/penguin04172/rallypilot-fms/internal/telemetry"
	"github.com/penguin04172/rallypilot-fms/web"
)

// finalPacketDelay lets the disabled packets sent at shutdown leave the socket.
const finalPacketDelay = 100 * time.Millisecond

// version is set at build time with -ldflags.
var version = "dev"

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "data", "directory for the database")
	secureCookies := flag.Bool("secure-cookies", false, "mark cookies Secure; set when behind HTTPS")
	dsBind := flag.String("ds-bind", "10.0.100.5", "field address for Driver Station traffic; empty means all interfaces")
	dsNoStationCheck := flag.Bool("ds-no-station-check", false, "skip checking DS addresses against team subnets; for flat networks")
	showVersion := flag.Bool("version", false, "print the version and exit")
	staticDir := flag.String("static", "static", "read-only directory of per-event audio, team images and sponsors")
	tbaURL := flag.String("tba-url", "", "The Blue Alliance base URL; empty means thebluealliance.com, set it to try tools/tba-sim")
	nexusURL := flag.String("nexus-url", "", "Nexus base URL; empty means frc.nexus, set it to try tools/nexus-sim")
	resetAdmin := flag.Bool("reset-admin", false, "give the admin account a new random password, print it and exit; for a lost password")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	// Closing the console window arrives as SIGTERM, so the FMS still shuts down cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *resetAdmin {
		if err := resetAdminPassword(ctx, *dataDir); err != nil {
			fmt.Fprintln(os.Stderr, "resetting the admin password failed:", err)
			os.Exit(1)
		}
		return
	}

	options := options{
		addr:          *addr,
		staticDir:     *staticDir,
		dataDir:       *dataDir,
		secureCookies: *secureCookies,
		dsBind:        *dsBind,
		checkStation:  !*dsNoStationCheck,
		tbaURL:        *tbaURL,
		nexusURL:      *nexusURL,
	}
	log, closeLog, err := openLog(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	err = run(ctx, log, options)
	if err != nil {
		log.Error("fatal", "error", err)
	}
	closeLog()
	if err != nil {
		os.Exit(1)
	}
}

// openLog logs to the console and to data/logs, so the log outlives the
// console window of a double-clicked FMS.
func openLog(dataDir string) (*slog.Logger, func(), error) {
	file, err := logfile.Open(filepath.Join(dataDir, "logs", "rallypilot.log"), logfile.DefaultMaxBytes, logfile.DefaultKeep)
	if err != nil {
		return nil, nil, err
	}
	log := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, file), nil))
	return log, func() { file.Close() }, nil
}

type options struct {
	staticDir     string
	addr          string
	dataDir       string
	secureCookies bool
	dsBind        string
	checkStation  bool
	tbaURL        string
	nexusURL      string
}

func run(ctx context.Context, log *slog.Logger, opts options) error {
	if err := os.MkdirAll(opts.dataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	db, err := store.Open(ctx, filepath.Join(opts.dataDir, "rallypilot.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	authService, err := auth.NewService(db)
	if err != nil {
		return err
	}
	if needsSetup, err := authService.NeedsSetup(ctx); err != nil {
		return fmt.Errorf("check accounts: %w", err)
	} else if needsSetup {
		// The first administrator is set on the FMS machine itself, from a browser
		// opened on localhost, so no password has to be copied from this console.
		fmt.Printf("\nFirst start: open http://localhost%s in a browser on this computer to set the admin password.\n\n", portOf(opts.addr))
	}
	if dataPath, err := filepath.Abs(opts.dataDir); err == nil {
		log.Info("data directory", "path", dataPath)
	}
	if power.KeepAwake(ctx) {
		log.Info("this computer will not sleep while the FMS runs")
	}

	// The DS service outlives the arena so the final disabled packets get sent.
	dsCtx, stopDS := context.WithCancel(context.Background())
	defer stopDS()
	dsServer := ds.NewServer(ds.Config{
		BindIP:       opts.dsBind,
		TCPPort:      ds.DefaultTCPPort,
		StatusPort:   ds.DefaultStatusPort,
		CheckStation: opts.checkStation,
		Log:          log,
	})
	events := event.NewStore(db)
	// Field devices start disabled and take the stored settings once the arena runs.
	fieldDevices := fielddevices.New(events, dsServer, log)
	// Each match loads with the event's clock; this only covers the idle display.
	fieldArena := arena.New(log, dsServer, fieldDevices.Network(), frc2026.Game{}.DefaultTimeline())
	stationNodes := stationnode.NewHub(&stationnode.Store{Database: db}, fieldArena.Snapshot, log)
	fieldArena.AttachField(fieldDevices.PLC(), stationNodes)
	teamsigns := teamsign.NewHub(&teamsign.Store{Database: db}, log)
	fieldArena.AttachTeamsigns(teamsigns)
	screens := presentation.New(presentation.DefaultScoreDwell)
	audienceRules := &presentation.RuleStore{DB: db}
	storedRules, err := audienceRules.Load(ctx)
	if err != nil {
		return fmt.Errorf("load audience rules: %w", err)
	}
	if err := screens.SetAutoSwitch(storedRules); err != nil {
		log.Warn("stored audience rules are invalid; using the defaults", "error", err)
	}

	recorder, err := telemetry.Open(ctx, telemetry.Config{
		Path: filepath.Join(opts.dataDir, "telemetry.db"),
		Log:  log,
	})
	if err != nil {
		return fmt.Errorf("open telemetry: %w", err)
	}
	defer recorder.Close()

	resultService := results.NewService(db)
	// OBS records each match; it never holds up match control.
	matchRecording := recording.New(recording.Config{DB: db, Log: log, HTTPPort: portNumber(opts.addr)})
	// Nexus hears about matches and breaks and sends lineups back; it needs the
	// flow for lineups, which is set once the flow exists.
	queueing := &nexusHooks{}
	var displayBroadcast *displays.Broadcast
	notifyDisplay := func(topic string) {
		if displayBroadcast != nil {
			displayBroadcast.Notify(topic)
		}
	}
	matchFlow := flow.New(flow.Config{
		OnChange:  notifyDisplay,
		OnPosted:  func(matchKey string) { displayBroadcast.Posted(matchKey) },
		Log:       log,
		DB:        db,
		Arena:     fieldArena,
		Results:   resultService,
		Score:     scoring.NewSession(),
		Recorder:  recorder,
		Screens:   screens,
		Recording: matchRecording,
		Queueing:  queueing,
		BackupDir: filepath.Join(opts.dataDir, "backups"),
	})
	nexusService := nexus.NewService(nexus.Config{DB: db, Log: log, Client: nexus.NewClient(opts.nexusURL, nil), Field: matchFlow})
	queueing.service = nexusService
	if err := matchFlow.Recover(ctx); err != nil {
		return fmt.Errorf("restore pending result: %w", err)
	}

	selection := allianceselect.NewService(db, resultService)
	displayStore := &displays.Store{Database: db}
	displayBroadcast = displays.NewBroadcast(displayStore, matchFlow, fieldArena, resultService, screens, selection)
	screens.OnChange = notifyDisplay
	screens.OnBreak = func(running bool, seconds int) {
		if running {
			nexusService.BreakStarted(seconds)
		} else {
			nexusService.BreakEnded()
		}
	}
	selection.OnChange = notifyDisplay
	events.OnChange = notifyDisplay
	resultService.OnChange = notifyDisplay

	// Uploads run in the background and never hold up match control.
	publisher := publish.NewWorker(publish.Config{
		DB:  db,
		Log: log,
		Targets: map[string]publish.NewTarget{
			publish.TargetScoreboard: scoreboard.New(version, nil),
			publish.TargetTBA:        tba.New(opts.tbaURL, nil),
		},
	})

	var background sync.WaitGroup
	background.Go(func() { displayBroadcast.Run(ctx) })
	background.Go(func() { publisher.Run(ctx) })
	background.Go(func() { matchRecording.Run(ctx) })
	background.Go(func() { nexusService.Run(ctx) })
	background.Go(func() { dsServer.Run(dsCtx) })
	background.Go(func() { recorder.Run(ctx) })
	background.Go(func() { matchFlow.Run(ctx) })
	arenaDone := make(chan struct{})
	background.Go(func() {
		defer close(arenaDone)
		fieldArena.Run(ctx)
	})
	background.Go(func() { fieldDevices.Run(ctx) })
	// The arena takes commands only while it runs, so the stored setup follows Run.
	if err := fieldDevices.Load(ctx, fieldArena); err != nil {
		log.Error("field devices not applied; check the field device settings", "error", err)
	}
	defer func() {
		<-arenaDone
		time.Sleep(finalPacketDelay)
		stopDS()
		background.Wait()
	}()

	server := &http.Server{
		Addr: opts.addr,
		Handler: api.New(api.Config{
			Broadcast:         displayBroadcast,
			Auth:              authService,
			Arena:             fieldArena,
			Flow:              matchFlow,
			Events:            events,
			FieldDevices:      fieldDevices,
			DSTiming:          dsServer,
			Publishing:        publisher,
			Recording:         matchRecording,
			Nexus:             nexusService,
			TBAImport:         tbaimport.New(db, events, opts.tbaURL, nil),
			StationNodes:      stationNodes,
			Teamsigns:         teamsigns,
			Results:           resultService,
			Presentation:      screens,
			AudienceRules:     audienceRules,
			BackupDir:         filepath.Join(opts.dataDir, "backups"),
			DataDir:           opts.dataDir,
			FieldAddress:      opts.dsBind,
			AllianceSelection: selection,
			Telemetry:         recorder,
			DB:                db,
			Log:               log,
			Version:           version,
			Web:               web.Dist(),
			SecureCookies:     opts.secureCookies,
			Displays:          displayStore,
			StaticDir:         opts.staticDir,
		}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: it would cut the long-lived WebSocket streams.
		// BaseContext ends those streams on shutdown, which Shutdown alone does not.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("server started", "addr", opts.addr, "version", version)
		fmt.Printf("\nRallyPilot FMS is running: open http://localhost%s on this computer. Closing this window stops the FMS.\n\n", portOf(opts.addr))
		serveErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	log.Info("shutting down")
	if err := server.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// resetAdminPassword gives the admin account a new random password and prints it.
// Anyone who can run this on the FMS machine could copy the database anyway, so
// it needs no other proof.
func resetAdminPassword(ctx context.Context, dataDir string) error {
	db, err := store.Open(ctx, filepath.Join(dataDir, "rallypilot.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	authService, err := auth.NewService(db)
	if err != nil {
		return err
	}
	password, err := authService.ResetAdmin(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("New password for the admin account: %s\nIt is shown only this once; sign in and change it right away.\n", password)
	return nil
}

// portOf turns a listen address such as ":8080" into the ":8080" part of a URL.
func portOf(addr string) string {
	if _, port, err := net.SplitHostPort(addr); err == nil {
		return ":" + port
	}
	return ""
}

// portNumber is the port of a listen address such as ":8080"; 80 when it has none.
func portNumber(addr string) int {
	if _, port, err := net.SplitHostPort(addr); err == nil {
		if number, err := strconv.Atoi(port); err == nil {
			return number
		}
	}
	return 80
}

// nexusHooks passes match events to Nexus once its service exists; the service
// needs the flow, which needs these hooks first.
type nexusHooks struct {
	service *nexus.Service
}

func (h *nexusHooks) MatchLoaded(matchKey string) {
	if h.service != nil {
		h.service.MatchLoaded(matchKey)
	}
}

func (h *nexusHooks) MatchStarted(matchKey string) {
	if h.service != nil {
		h.service.MatchStarted(matchKey)
	}
}

func (h *nexusHooks) MatchPosted(matchKey string) {
	if h.service != nil {
		h.service.MatchPosted(matchKey)
	}
}
