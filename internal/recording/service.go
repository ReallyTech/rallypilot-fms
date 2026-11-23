package recording

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/obsws"
)

// The scenes and browser sources FMS keeps in OBS.
const (
	CoverScene   = "RallyPilot Cover"
	MatchScene   = "RallyPilot Match"
	CoverInput   = "RallyPilot Cover Page"
	OverlayInput = "RallyPilot Overlay"
)

const (
	callTimeout  = 5 * time.Second
	dialTimeout  = 5 * time.Second
	firstRetry   = 2 * time.Second
	longestRetry = 30 * time.Second
	pollPeriod   = 5 * time.Second
	// stopWait bounds the wait for OBS to close a file after StopRecord.
	stopWait       = 15 * time.Second
	stopPollPeriod = 100 * time.Millisecond
	jobQueue       = 64
	// filenameDate keeps every file name unique, in OBS's own format codes.
	filenameDate = " %CCYY-%MM-%DD %hh-%mm-%ss"
)

// unsafeFilename matches what should not go into a file name.
var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// leftoverFilename matches the file name format FMS sets for a match.
var leftoverFilename = regexp.MustCompile(`^[A-Za-z0-9_-]+` + regexp.QuoteMeta(filenameDate) + `$`)

// obsDefaultFilename is OBS's own file name format.
const obsDefaultFilename = "%CCYY-%MM-%DD %hh-%mm-%ss"

// Stage is where the current match's recording is.
type Stage string

const (
	StageIdle     Stage = "idle"     // Not recording a match.
	StageCover    Stage = "cover"    // Recording the cover before pausing.
	StageReady    Stage = "ready"    // Cover recorded; paused until the match starts.
	StageLive     Stage = "live"     // Recording the match.
	StageStopping Stage = "stopping" // Posted; recording the result before stopping.
)

// MatchRef names a match being recorded.
type MatchRef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Play  int    `json:"play"`
}

// Video is OBS's canvas and output size.
type Video struct {
	BaseWidth    int     `json:"baseWidth"`
	BaseHeight   int     `json:"baseHeight"`
	OutputWidth  int     `json:"outputWidth"`
	OutputHeight int     `json:"outputHeight"`
	FPS          float64 `json:"fps"`
}

// Status is what the console shows about OBS.
type Status struct {
	Enabled          bool   `json:"enabled"`
	Connected        bool   `json:"connected"`
	Error            string `json:"error,omitempty"`
	Warning          string `json:"warning,omitempty"`
	OBSVersion       string `json:"obsVersion,omitempty"`
	WebSocketVersion string `json:"webSocketVersion,omitempty"`
	Recording        bool   `json:"recording"`
	Paused           bool   `json:"paused"`
	RecordDirectory  string `json:"recordDirectory,omitempty"`
	Video            *Video `json:"video,omitempty"`
	SuggestedVideo   Video  `json:"suggestedVideo"`
	CanvasMatches    bool   `json:"canvasMatches"`
	// OutputsActive is true while OBS streams, records or runs its virtual
	// camera, when the canvas cannot be changed.
	OutputsActive bool      `json:"outputsActive"`
	Stage         Stage     `json:"stage"`
	Match         *MatchRef `json:"match,omitempty"`
	LastFile      string    `json:"lastFile,omitempty"`
	// PageAddress is where OBS loads the FMS pages from.
	PageAddress string `json:"pageAddress,omitempty"`
}

// Config holds a Service's dependencies.
type Config struct {
	DB  *sql.DB
	Log *slog.Logger
	// HTTPPort is the port OBS loads the FMS pages from.
	HTTPPort int
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Service drives OBS for every match. Match hooks never block; one goroutine
// owns the OBS connection and handles everything in order.
type Service struct {
	cfg       Config
	jobs      chan func(context.Context)
	reconnect chan struct{}

	statusMu sync.Mutex
	status   Status

	// The rest belongs to the Run goroutine.
	settings         Settings
	client           *obsws.Client
	retryDelay       time.Duration
	retry            *time.Timer
	poll             *time.Ticker
	stage            Stage
	current          *MatchRef // The match on the field.
	recorded         *MatchRef // The match the recording is for.
	running          bool
	pendingCover     bool
	pauseUnsupported bool
	coverTimer       *time.Timer
	stopTimer        *time.Timer
	switchTimer      *time.Timer
	originalFilename string
	filenameSet      bool
	obsRecording     bool
	// ownStops counts the stops FMS asked for whose events have not arrived.
	ownStops  int
	obsPaused bool
	warning   string
	lastError string
}

// New returns a Service. Call Run to start it.
func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Service{
		cfg:       cfg,
		jobs:      make(chan func(context.Context), jobQueue),
		reconnect: make(chan struct{}, 1),
		stage:     StageIdle,
	}
	s.status = Status{Stage: StageIdle}
	return s
}

// Settings returns the stored settings.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	return LoadSettings(ctx, s.cfg.DB)
}

// SaveSettings stores the settings and connects again with them.
func (s *Service) SaveSettings(ctx context.Context, settings Settings) error {
	if err := SaveSettings(ctx, s.cfg.DB, settings); err != nil {
		return err
	}
	s.Reconnect()
	return nil
}

// Reconnect drops the connection and connects again with the stored settings.
func (s *Service) Reconnect() {
	select {
	case s.reconnect <- struct{}{}:
	default:
	}
}

// Status returns how OBS is doing.
func (s *Service) Status() Status {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	return s.status
}

// Files returns the latest recordings.
func (s *Service) Files(ctx context.Context) ([]File, error) {
	return ListFiles(ctx, s.cfg.DB)
}

// ApplyCanvas sets OBS's canvas and output to the FMS size and frame rate.
func (s *Service) ApplyCanvas(ctx context.Context) error {
	return s.ask(ctx, func(ctx context.Context) error {
		if s.client == nil {
			return messages.Wrap(event.ErrConflict, "recording.not_connected")
		}
		s.refresh(ctx)
		if s.Status().OutputsActive {
			return messages.Wrap(event.ErrConflict, "recording.outputs_active")
		}
		err := s.call(ctx, "SetVideoSettings", map[string]any{
			"baseWidth": CanvasWidth, "baseHeight": CanvasHeight,
			"outputWidth": CanvasWidth, "outputHeight": CanvasHeight,
			"fpsNumerator": s.settings.FPS, "fpsDenominator": 1,
		}, nil)
		s.refresh(ctx)
		if err != nil {
			return messages.WrapCause(event.ErrConflict, err, "recording.request_failed")
		}
		return nil
	})
}

// ask runs work on the Run goroutine and waits for its answer.
func (s *Service) ask(ctx context.Context, work func(context.Context) error) error {
	reply := make(chan error, 1)
	select {
	case s.jobs <- func(ctx context.Context) { reply <- work(ctx) }:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// tell queues work for the Run goroutine without waiting, so match control is
// never held up by OBS.
func (s *Service) tell(work func(context.Context)) {
	select {
	case s.jobs <- work:
	default:
		s.cfg.Log.Error("recording: event dropped, the queue is full")
	}
}

// MatchLoaded follows a scheduled match being put on the field.
func (s *Service) MatchLoaded(key, label string, play int) {
	match := MatchRef{Key: key, Label: label, Play: play}
	s.tell(func(ctx context.Context) { s.loaded(ctx, match) })
}

// MatchStarted follows the match clock starting.
func (s *Service) MatchStarted() {
	s.tell(s.started)
}

// MatchEnded follows the match clock stopping.
func (s *Service) MatchEnded(aborted bool) {
	s.tell(func(ctx context.Context) { s.ended(ctx, aborted) })
}

// MatchPosted follows a result being posted.
func (s *Service) MatchPosted(matchKey string) {
	s.tell(func(ctx context.Context) { s.posted(ctx, matchKey) })
}

// MatchCleared follows the field being emptied without a result: a discard, a
// test match, or a schedule change.
func (s *Service) MatchCleared() {
	s.tell(s.cleared)
}

func timerC(timer *time.Timer) <-chan time.Time {
	if timer == nil {
		return nil
	}
	return timer.C
}

// Run connects to OBS and handles match events until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.poll = time.NewTicker(pollPeriod)
	defer s.poll.Stop()
	s.connect(ctx)
	s.publish()
	for {
		var events <-chan obsws.Event
		var lost <-chan struct{}
		if s.client != nil {
			events, lost = s.client.Events(), s.client.Done()
		}
		select {
		case <-ctx.Done():
			s.stopOwnRecording()
			s.disconnect()
			return
		case job := <-s.jobs:
			job(ctx)
		case <-s.reconnect:
			if s.keepConnection(ctx) {
				break
			}
			s.stopOwnRecording()
			s.disconnect()
			s.retryDelay = 0
			s.connect(ctx)
		case <-timerC(s.retry):
			s.retry = nil
			s.connect(ctx)
		case obsEvent := <-events:
			s.handleOBSEvent(obsEvent)
		case <-lost:
			s.connectionLost()
		case <-timerC(s.coverTimer):
			s.coverTimer = nil
			s.coverDone(ctx)
		case <-timerC(s.stopTimer):
			s.stopTimer = nil
			s.stopDue(ctx)
		case <-timerC(s.switchTimer):
			s.switchTimer = nil
			s.showMatch(ctx)
		case <-s.poll.C:
			if s.client != nil {
				s.refresh(ctx)
			}
		}
		s.publish()
	}
}

// keepConnection takes new settings that do not change where OBS is, so saving
// the cover seconds or pressing reconnect mid-match leaves the recording alone.
func (s *Service) keepConnection(ctx context.Context) bool {
	if s.client == nil {
		return false
	}
	settings, err := LoadSettings(ctx, s.cfg.DB)
	if err != nil || !settings.Enabled || settings.Host != s.settings.Host ||
		settings.Port != s.settings.Port || settings.Password != s.settings.Password {
		return false
	}
	s.settings = settings
	return true
}

// stopOwnRecording stops a recording FMS started before it lets go of OBS, so
// closing FMS or changing the settings never leaves OBS recording.
func (s *Service) stopOwnRecording() {
	if s.client == nil || s.stage == StageIdle {
		return
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), callTimeout+stopWait)
	defer cancel()
	s.stopRecording(stopCtx, s.stage == StageLive || s.stage == StageStopping)
}

func (s *Service) connect(ctx context.Context) {
	settings, err := LoadSettings(ctx, s.cfg.DB)
	if err != nil {
		s.cfg.Log.Error("recording: read settings", "error", err)
		return
	}
	s.settings = settings
	s.lastError = ""
	s.publish()
	if !settings.Enabled {
		return
	}
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	client, err := obsws.Dial(dialCtx, settings.Host, settings.Port, settings.Password)
	cancel()
	if err != nil {
		if errors.Is(err, obsws.ErrAuthentication) {
			s.lastError = messages.New("recording.auth_failed").String()
		} else {
			s.lastError = messages.New("recording.connect_failed", "error", err.Error()).String()
		}
		s.scheduleRetry()
		return
	}
	s.client = client
	s.retryDelay = 0
	s.cfg.Log.Info("recording: connected to OBS", "host", settings.Host, "version", client.Version)
	s.filenameSet = false
	var filename struct {
		Value string `json:"parameterValue"`
	}
	if err := s.call(ctx, "GetProfileParameter", map[string]string{
		"parameterCategory": "Output", "parameterName": "FilenameFormatting",
	}, &filename); err == nil {
		s.originalFilename = filename.Value
		// A match name left behind by an FMS that stopped without cleaning up
		// is not the operator's own format; OBS's default stands in for it.
		if leftoverFilename.MatchString(filename.Value) {
			s.originalFilename = obsDefaultFilename
			s.filenameSet = true
		}
	}
	s.refresh(ctx)
	s.stopLeftoverCover(ctx)
	if err := s.ensureScenes(ctx); err != nil {
		s.fail(err)
	}
	if s.filenameSet && s.stage == StageIdle {
		s.restoreFilename(ctx)
	}
	// A match already waiting on the field still gets its cover.
	if s.current != nil && !s.running && s.stage == StageIdle {
		s.beginCover(ctx, *s.current)
	}
}

// stopLeftoverCover stops a paused recording on the cover scene. Nobody but FMS
// records there, so it is a cover left by an FMS that stopped without cleaning
// up, and it would block every recording after it.
func (s *Service) stopLeftoverCover(ctx context.Context) {
	if !s.obsRecording || !s.obsPaused {
		return
	}
	var program struct {
		Scene string `json:"currentProgramSceneName"`
	}
	if err := s.call(ctx, "GetCurrentProgramScene", nil, &program); err != nil || program.Scene != CoverScene {
		return
	}
	if err := s.call(ctx, "StopRecord", nil, nil); err != nil {
		s.fail(err)
		return
	}
	s.ownStops++
	s.waitStopped(ctx)
	s.obsRecording, s.obsPaused = false, false
	s.cfg.Log.Warn("recording: stopped a cover recording left from before FMS restarted")
}

func (s *Service) scheduleRetry() {
	if s.retryDelay == 0 {
		s.retryDelay = firstRetry
	} else {
		s.retryDelay = min(s.retryDelay*2, longestRetry)
	}
	s.retry = time.NewTimer(s.retryDelay)
}

func (s *Service) disconnect() {
	if s.retry != nil {
		s.retry.Stop()
		s.retry = nil
	}
	if s.client != nil {
		s.client.Close()
		s.client = nil
	}
	s.resetRecording()
	s.ownStops = 0
	s.warning = ""
}

func (s *Service) connectionLost() {
	s.client = nil
	if s.stage != StageIdle {
		s.warning = messages.New("recording.lost_while_recording").String()
	}
	s.resetRecording()
	s.ownStops = 0
	s.lastError = messages.New("recording.connection_lost").String()
	s.cfg.Log.Warn("recording: lost the OBS connection")
	s.scheduleRetry()
}

// resetRecording forgets the recording in progress without telling OBS.
func (s *Service) resetRecording() {
	for _, timer := range []**time.Timer{&s.coverTimer, &s.stopTimer, &s.switchTimer} {
		if *timer != nil {
			(*timer).Stop()
			*timer = nil
		}
	}
	s.stage = StageIdle
	s.recorded = nil
	s.pendingCover = false
	s.obsRecording, s.obsPaused = false, false
}

func (s *Service) call(ctx context.Context, request string, data, out any) error {
	if s.client == nil {
		return messages.Wrap(event.ErrConflict, "recording.not_connected")
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return s.client.Call(callCtx, request, data, out)
}

// fail records an OBS failure for the console and the log.
func (s *Service) fail(err error) {
	s.lastError = messages.New("recording.request_failed", "error", messages.Describe(err)).String()
	s.cfg.Log.Error("recording: OBS request failed", "error", err)
}

// refresh reads what the status page shows.
func (s *Service) refresh(ctx context.Context) {
	var version struct {
		OBS       string `json:"obsVersion"`
		WebSocket string `json:"obsWebSocketVersion"`
	}
	var video struct {
		BaseWidth    int `json:"baseWidth"`
		BaseHeight   int `json:"baseHeight"`
		OutputWidth  int `json:"outputWidth"`
		OutputHeight int `json:"outputHeight"`
		Numerator    int `json:"fpsNumerator"`
		Denominator  int `json:"fpsDenominator"`
	}
	var record, stream, virtualCam struct {
		Active bool `json:"outputActive"`
		Paused bool `json:"outputPaused"`
	}
	var directory struct {
		Path string `json:"recordDirectory"`
	}
	for _, step := range []struct {
		request string
		out     any
	}{
		{"GetVersion", &version}, {"GetVideoSettings", &video}, {"GetRecordStatus", &record},
		{"GetStreamStatus", &stream}, {"GetVirtualCamStatus", &virtualCam}, {"GetRecordDirectory", &directory},
	} {
		if err := s.call(ctx, step.request, nil, step.out); err != nil && !obsws.HasCode(err, 204) {
			if errors.Is(err, obsws.ErrClosed) {
				return
			}
			s.cfg.Log.Warn("recording: read OBS state", "request", step.request, "error", err)
		}
	}
	s.obsRecording, s.obsPaused = record.Active, record.Paused
	fps := 0.0
	if video.Denominator > 0 {
		fps = float64(video.Numerator) / float64(video.Denominator)
	}
	s.statusMu.Lock()
	s.status.OBSVersion = version.OBS
	s.status.WebSocketVersion = version.WebSocket
	s.status.Video = &Video{
		BaseWidth: video.BaseWidth, BaseHeight: video.BaseHeight,
		OutputWidth: video.OutputWidth, OutputHeight: video.OutputHeight, FPS: fps,
	}
	s.status.OutputsActive = record.Active || stream.Active || virtualCam.Active
	s.status.RecordDirectory = directory.Path
	s.statusMu.Unlock()
}

// publish copies the Run goroutine's state into the status the console reads.
func (s *Service) publish() {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	status := &s.status
	status.Enabled = s.settings.Enabled
	status.Connected = s.client != nil
	status.Error = s.lastError
	status.Warning = s.warning
	status.Recording = s.obsRecording
	status.Paused = s.obsPaused
	status.Stage = s.stage
	status.SuggestedVideo = Video{
		BaseWidth: CanvasWidth, BaseHeight: CanvasHeight,
		OutputWidth: CanvasWidth, OutputHeight: CanvasHeight, FPS: float64(s.settings.FPS),
	}
	status.Match = nil
	if s.recorded != nil {
		match := *s.recorded
		status.Match = &match
	}
	if s.client == nil {
		status.Video = nil
		status.OBSVersion, status.WebSocketVersion, status.RecordDirectory, status.PageAddress = "", "", "", ""
		status.OutputsActive = false
	} else {
		status.PageAddress = s.pageAddress()
	}
	status.CanvasMatches = status.Video != nil && *status.Video == status.SuggestedVideo
}

func (s *Service) pageAddress() string {
	return "http://" + net.JoinHostPort(s.client.LocalIP, strconv.Itoa(s.cfg.HTTPPort))
}

func browserSettings(url string) map[string]any {
	return map[string]any{
		"url": url, "width": CanvasWidth, "height": CanvasHeight,
		"shutdown": false, "restart_when_active": false, "reroute_audio": false,
	}
}

// ensureScenes creates the cover and match scenes, or brings their pages up to
// date. Operators add their cameras to the match scene below the overlay.
func (s *Service) ensureScenes(ctx context.Context) error {
	address := s.pageAddress()
	wanted := []struct{ scene, input, url string }{
		{CoverScene, CoverInput, address + "/display?type=cover"},
		{MatchScene, OverlayInput, address + "/display?type=audience&background=transparent"},
	}
	var list struct {
		Scenes []struct {
			Name string `json:"sceneName"`
		} `json:"scenes"`
	}
	if err := s.call(ctx, "GetSceneList", nil, &list); err != nil {
		return err
	}
	have := map[string]bool{}
	for _, scene := range list.Scenes {
		have[scene.Name] = true
	}
	for _, want := range wanted {
		if !have[want.scene] {
			if err := s.call(ctx, "CreateScene", map[string]string{"sceneName": want.scene}, nil); err != nil {
				return err
			}
		}
		var current struct {
			Settings struct {
				URL    string  `json:"url"`
				Width  float64 `json:"width"`
				Height float64 `json:"height"`
			} `json:"inputSettings"`
		}
		err := s.call(ctx, "GetInputSettings", map[string]string{"inputName": want.input}, &current)
		switch {
		case obsws.HasCode(err, obsws.CodeResourceNotFound):
			if err := s.call(ctx, "CreateInput", map[string]any{
				"sceneName": want.scene, "inputName": want.input, "inputKind": "browser_source",
				"inputSettings": browserSettings(want.url), "sceneItemEnabled": true,
			}, nil); err != nil {
				return err
			}
			continue
		case err != nil:
			return err
		}
		// Changing a browser source reloads its page, which would flash in the
		// cover, so it is only touched when it is out of date.
		page := current.Settings
		if page.URL != want.url || page.Width != CanvasWidth || page.Height != CanvasHeight {
			if err := s.call(ctx, "SetInputSettings", map[string]any{
				"inputName": want.input, "inputSettings": browserSettings(want.url), "overlay": true,
			}, nil); err != nil {
				return err
			}
		}
		err = s.call(ctx, "GetSceneItemId", map[string]string{"sceneName": want.scene, "sourceName": want.input}, nil)
		if obsws.HasCode(err, obsws.CodeResourceNotFound) {
			err = s.call(ctx, "CreateSceneItem", map[string]any{
				"sceneName": want.scene, "sourceName": want.input, "sceneItemEnabled": true,
			}, nil)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) handleOBSEvent(obsEvent obsws.Event) {
	if obsEvent.Type != "RecordStateChanged" {
		return
	}
	var data struct {
		Active bool   `json:"outputActive"`
		State  string `json:"outputState"`
	}
	if json.Unmarshal(obsEvent.Data, &data) != nil {
		return
	}
	switch data.State {
	case "OBS_WEBSOCKET_OUTPUT_STARTED", "OBS_WEBSOCKET_OUTPUT_RESUMED":
		s.obsRecording, s.obsPaused = true, false
	case "OBS_WEBSOCKET_OUTPUT_PAUSED":
		s.obsRecording, s.obsPaused = true, true
	case "OBS_WEBSOCKET_OUTPUT_STOPPED":
		// The event for a stop FMS asked for can arrive after the next recording
		// began, so it says nothing about that one.
		if s.ownStops > 0 {
			s.ownStops--
			return
		}
		s.obsRecording, s.obsPaused = false, false
		if s.stage != StageIdle {
			s.warning = messages.New("recording.stopped_in_obs").String()
			s.cfg.Log.Warn("recording: the recording was stopped in OBS", "match", s.recorded)
			s.resetRecording()
		}
	}
}

// setFilename names the next recording after the match, in OBS's own format.
func (s *Service) setFilename(ctx context.Context, match MatchRef) {
	settings, err := event.GetSettings(ctx, s.cfg.DB)
	name := match.Key
	if err == nil && settings.EventKey != "" {
		name = settings.EventKey + "_" + name
	}
	if match.Play > 1 {
		name += fmt.Sprintf("-play%d", match.Play)
	}
	name = unsafeFilename.ReplaceAllString(name, "_") + filenameDate
	if err := s.call(ctx, "SetProfileParameter", map[string]string{
		"parameterCategory": "Output", "parameterName": "FilenameFormatting", "parameterValue": name,
	}, nil); err != nil {
		s.cfg.Log.Warn("recording: set the file name", "error", err)
		return
	}
	s.filenameSet = true
}

// restoreFilename puts back the operator's own file name format.
func (s *Service) restoreFilename(ctx context.Context) {
	if !s.filenameSet || s.originalFilename == "" {
		return
	}
	if err := s.call(ctx, "SetProfileParameter", map[string]string{
		"parameterCategory": "Output", "parameterName": "FilenameFormatting", "parameterValue": s.originalFilename,
	}, nil); err != nil {
		s.cfg.Log.Warn("recording: restore the file name", "error", err)
		return
	}
	s.filenameSet = false
}

// startRecording starts OBS recording on the given scene.
func (s *Service) startRecording(ctx context.Context, match MatchRef, scene string) bool {
	if err := s.ensureScenes(ctx); err != nil {
		s.fail(err)
		return false
	}
	if s.obsRecording {
		s.warning = messages.New("recording.already_recording").String()
		return false
	}
	s.setFilename(ctx, match)
	if err := s.call(ctx, "SetCurrentProgramScene", map[string]string{"sceneName": scene}, nil); err != nil {
		s.fail(err)
		s.restoreFilename(ctx)
		return false
	}
	if err := s.call(ctx, "StartRecord", nil, nil); err != nil {
		if obsws.HasCode(err, obsws.CodeOutputRunning) {
			s.warning = messages.New("recording.already_recording").String()
		} else {
			s.fail(err)
		}
		s.restoreFilename(ctx)
		return false
	}
	s.obsRecording, s.obsPaused = true, false
	recorded := match
	s.recorded = &recorded
	s.lastError, s.warning = "", ""
	return true
}

func (s *Service) beginCover(ctx context.Context, match MatchRef) {
	if s.pauseUnsupported {
		// The cover shows at the start of the match instead.
		return
	}
	if !s.startRecording(ctx, match, CoverScene) {
		return
	}
	s.stage = StageCover
	s.coverTimer = time.NewTimer(time.Duration(s.settings.CoverSeconds) * time.Second)
}

// coverDone pauses the recording until the match starts.
func (s *Service) coverDone(ctx context.Context) {
	if s.stage != StageCover {
		return
	}
	if err := s.call(ctx, "PauseRecord", nil, nil); err != nil {
		s.fail(err)
	}
	var record struct {
		Paused bool `json:"outputPaused"`
	}
	if err := s.call(ctx, "GetRecordStatus", nil, &record); err == nil && record.Paused {
		s.obsPaused = true
		s.stage = StageReady
		return
	}
	// OBS cannot pause when recording shares the streaming encoder. This short
	// file holds only the cover; from now on the cover opens each match instead.
	s.pauseUnsupported = true
	s.stopRecording(ctx, false)
	s.warning = messages.New("recording.pause_unsupported").String()
	s.cfg.Log.Warn("recording: OBS cannot pause; the cover will open each match instead")
}

func (s *Service) loaded(ctx context.Context, match MatchRef) {
	s.current = &match
	s.running = false
	if s.client == nil {
		return
	}
	switch s.stage {
	case StageStopping:
		// The posted result is still being recorded; the cover follows.
		s.pendingCover = true
		return
	case StageCover, StageReady:
		if s.recorded != nil && *s.recorded == match {
			return
		}
		s.stopRecording(ctx, false)
	case StageLive:
		s.stopRecording(ctx, true)
	}
	s.beginCover(ctx, match)
}

func (s *Service) started(ctx context.Context) {
	s.running = true
	if s.client == nil || s.current == nil {
		return
	}
	switch s.stage {
	case StageReady:
		s.showMatch(ctx)
		if err := s.call(ctx, "ResumeRecord", nil, nil); err != nil {
			s.fail(err)
			return
		}
		s.obsPaused = false
		s.stage = StageLive
	case StageCover:
		s.coverTimer.Stop()
		s.coverTimer = nil
		s.showMatch(ctx)
		s.stage = StageLive
	case StageStopping:
		s.stopRecording(ctx, true)
		s.startLive(ctx)
	case StageIdle:
		s.startLive(ctx)
	}
}

// startLive starts recording as the match starts. When OBS cannot pause, the
// cover shows for its few seconds first.
func (s *Service) startLive(ctx context.Context) {
	scene := MatchScene
	if s.pauseUnsupported {
		scene = CoverScene
	}
	if !s.startRecording(ctx, *s.current, scene) {
		return
	}
	s.stage = StageLive
	if s.pauseUnsupported {
		s.switchTimer = time.NewTimer(time.Duration(s.settings.CoverSeconds) * time.Second)
	}
}

func (s *Service) showMatch(ctx context.Context) {
	if err := s.call(ctx, "SetCurrentProgramScene", map[string]string{"sceneName": MatchScene}, nil); err != nil {
		s.fail(err)
	}
}

func (s *Service) ended(ctx context.Context, aborted bool) {
	s.running = false
	if aborted && s.stage == StageLive {
		s.stopRecording(ctx, true)
	}
}

func (s *Service) posted(ctx context.Context, matchKey string) {
	if s.current != nil && s.current.Key == matchKey {
		s.current = nil
	}
	if s.stage != StageLive || s.recorded == nil || s.recorded.Key != matchKey {
		return
	}
	if s.settings.StopDelaySeconds == 0 {
		s.stopRecording(ctx, true)
		return
	}
	s.stage = StageStopping
	s.stopTimer = time.NewTimer(time.Duration(s.settings.StopDelaySeconds) * time.Second)
}

func (s *Service) stopDue(ctx context.Context) {
	if s.stage != StageStopping {
		return
	}
	coverNext := s.pendingCover
	s.stopRecording(ctx, true)
	if coverNext && s.current != nil && !s.running {
		s.beginCover(ctx, *s.current)
	}
}

func (s *Service) cleared(ctx context.Context) {
	s.current = nil
	s.running = false
	s.pendingCover = false
	if s.stage != StageIdle && s.stage != StageStopping {
		s.stopRecording(ctx, s.stage == StageLive)
	}
}

// waitStopped waits for OBS to finish writing the file. OBS answers StopRecord
// before the output has closed, and refuses a new recording until it has.
func (s *Service) waitStopped(ctx context.Context) {
	deadline := time.Now().Add(stopWait)
	for time.Now().Before(deadline) {
		var record struct {
			Active bool `json:"outputActive"`
		}
		if err := s.call(ctx, "GetRecordStatus", nil, &record); err != nil || !record.Active {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(stopPollPeriod):
		}
	}
	s.cfg.Log.Warn("recording: OBS is still finishing the last file")
}

// stopRecording stops OBS and, for a recording that holds a match, keeps its
// file in the list.
func (s *Service) stopRecording(ctx context.Context, holdsMatch bool) {
	recorded := s.recorded
	stage := s.stage
	s.resetRecording()
	if stage == StageIdle {
		return
	}
	var stopped struct {
		Path string `json:"outputPath"`
	}
	err := s.call(ctx, "StopRecord", nil, &stopped)
	if err == nil {
		s.ownStops++
		s.waitStopped(ctx)
	}
	s.restoreFilename(ctx)
	if err != nil && !obsws.HasCode(err, obsws.CodeOutputNotRunning) {
		s.fail(err)
		return
	}
	if !holdsMatch || recorded == nil || stopped.Path == "" {
		return
	}
	s.statusMu.Lock()
	s.status.LastFile = stopped.Path
	s.statusMu.Unlock()
	s.cfg.Log.Info("recording: saved", "match", recorded.Key, "path", stopped.Path)
	if _, err := s.cfg.DB.ExecContext(ctx, `INSERT INTO recordings (match_key, play, label, path, stopped_at)
		VALUES (?, ?, ?, ?, ?)`, recorded.Key, recorded.Play, recorded.Label, stopped.Path, s.cfg.Now().UnixMilli()); err != nil {
		s.cfg.Log.Error("recording: remember the file", "error", err)
	}
}
