package recording_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/obsws/fakeobs"
	"github.com/penguin04172/rallypilot-fms/internal/recording"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

type harness struct {
	t       *testing.T
	obs     *fakeobs.Server
	service *recording.Service
	ctx     context.Context
	// stop ends the service, as closing FMS does; calling it again is harmless.
	stop func()
}

func start(t *testing.T, prepare func(*fakeobs.Server)) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "fms.db"))
	if err != nil {
		t.Fatal(err)
	}
	obs := fakeobs.Start()
	obs.Password = "booth"
	if prepare != nil {
		prepare(obs)
	}
	host, port := obs.Address()
	service := recording.New(recording.Config{DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), HTTPPort: 8080})
	settings := recording.Settings{
		Enabled: true, Host: host, Port: port, Password: "booth", CoverSeconds: 1, StopDelaySeconds: 1, FPS: 30,
	}
	if err := recording.SaveSettings(ctx, db, settings); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.Run(ctx)
	}()
	h := &harness{t: t, obs: obs, service: service, ctx: ctx}
	h.stop = func() {
		cancel()
		<-done
	}
	t.Cleanup(func() {
		h.stop()
		obs.Close()
		db.Close()
	})
	h.waitFor("connected", func(status recording.Status) bool { return status.Connected })
	return h
}

func (h *harness) waitFor(what string, ok func(recording.Status) bool) recording.Status {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if status := h.service.Status(); ok(status) {
			return status
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.t.Fatalf("timed out waiting for %s: %+v", what, h.service.Status())
	return recording.Status{}
}

func (h *harness) program() string {
	h.obs.Lock()
	defer h.obs.Unlock()
	return h.obs.Program
}

func TestCoverThenMatchThenPostedResult(t *testing.T) {
	h := start(t, nil)
	h.obs.Lock()
	scenes, inputs := h.obs.Scenes, h.obs.Inputs
	h.obs.Unlock()
	if len(scenes) != 3 || inputs[recording.CoverInput]["url"] != "http://127.0.0.1:8080/display?type=cover" {
		t.Fatalf("scenes %v, inputs %v", scenes, inputs)
	}

	h.service.MatchLoaded("qm1", "Qualification 1", 1)
	h.waitFor("cover recorded", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	if h.program() != recording.CoverScene {
		t.Fatalf("program %q during the cover", h.program())
	}
	h.obs.Lock()
	filename, paused := h.obs.Filename, h.obs.Paused
	h.obs.Unlock()
	if !strings.HasPrefix(filename, "qm1 ") || !paused {
		t.Fatalf("filename %q, paused %v", filename, paused)
	}

	h.service.MatchStarted()
	h.waitFor("live", func(status recording.Status) bool { return status.Stage == recording.StageLive && !status.Paused })
	if h.program() != recording.MatchScene {
		t.Fatalf("program %q while live", h.program())
	}
	h.service.MatchEnded(false)
	h.service.MatchPosted("qm1")
	h.service.MatchLoaded("qm2", "Qualification 2", 1)
	h.waitFor("stopping", func(status recording.Status) bool { return status.Stage == recording.StageStopping })
	status := h.waitFor("next cover", func(status recording.Status) bool {
		return status.Stage == recording.StageReady && status.Match != nil && status.Match.Key == "qm2"
	})
	if !strings.Contains(status.LastFile, "qm1") {
		t.Fatalf("last file %q", status.LastFile)
	}
	files, err := h.service.Files(h.ctx)
	if err != nil || len(files) != 1 || files[0].MatchKey != "qm1" || files[0].Label != "Qualification 1" {
		t.Fatalf("files %+v, %v", files, err)
	}
	h.obs.Lock()
	recorded := len(h.obs.Files)
	h.obs.Unlock()
	if recorded != 1 {
		t.Fatalf("OBS made %d files", recorded)
	}
	// Up-to-date pages are left alone, since changing one reloads it.
	if changed := h.obs.CallsOf("SetInputSettings"); len(changed) != 0 {
		t.Fatalf("pages changed %d times", len(changed))
	}
}

func TestOutdatedPageAddressIsUpdated(t *testing.T) {
	h := start(t, func(obs *fakeobs.Server) {
		obs.Scenes = append(obs.Scenes, recording.CoverScene)
		obs.Inputs[recording.CoverInput] = map[string]any{"url": "http://10.0.0.9:8080/display?type=cover", "width": 1920.0, "height": 1080.0}
		obs.Items[recording.CoverInput] = []string{recording.CoverScene}
	})
	h.obs.Lock()
	url := h.obs.Inputs[recording.CoverInput]["url"]
	h.obs.Unlock()
	if url != "http://127.0.0.1:8080/display?type=cover" {
		t.Fatalf("cover page %v", url)
	}
}

// Real OBS answers StopRecord before the file is closed and refuses a new
// recording until then; the next cover must wait for it.
func TestNextCoverWaitsForOBSToFinishTheFile(t *testing.T) {
	h := start(t, func(obs *fakeobs.Server) { obs.FinishDelay = 500 * time.Millisecond })
	h.service.MatchLoaded("qm1", "Qualification 1", 1)
	h.waitFor("cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	h.service.MatchStarted()
	h.service.MatchEnded(false)
	h.service.MatchPosted("qm1")
	h.service.MatchLoaded("qm2", "Qualification 2", 1)
	status := h.waitFor("next cover", func(status recording.Status) bool {
		return status.Stage == recording.StageReady && status.Match != nil && status.Match.Key == "qm2"
	})
	if status.Warning != "" || status.Error != "" {
		t.Fatalf("warning %q, error %q", status.Warning, status.Error)
	}
	if files, _ := h.service.Files(h.ctx); len(files) != 1 || files[0].MatchKey != "qm1" {
		t.Fatalf("files %+v", files)
	}
}

func TestReloadingAnotherMatchStartsAFreshCover(t *testing.T) {
	h := start(t, nil)
	h.service.MatchLoaded("qm1", "", 1)
	h.waitFor("first cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	h.service.MatchLoaded("qm3", "", 1)
	h.waitFor("second cover", func(status recording.Status) bool {
		return status.Stage == recording.StageReady && status.Match.Key == "qm3"
	})
	if files, _ := h.service.Files(h.ctx); len(files) != 0 {
		t.Fatalf("a cover-only file was listed: %+v", files)
	}
	h.service.MatchCleared()
	h.waitFor("cleared", func(status recording.Status) bool { return status.Stage == recording.StageIdle && !status.Recording })
}

func TestCoverOpensTheMatchWhenOBSCannotPause(t *testing.T) {
	h := start(t, func(obs *fakeobs.Server) { obs.CannotPause = true })
	h.service.MatchLoaded("qm1", "", 1)
	h.waitFor("pause refused", func(status recording.Status) bool {
		return status.Warning != "" && status.Stage == recording.StageIdle
	})
	h.service.MatchStarted()
	h.waitFor("live on the cover", func(status recording.Status) bool { return status.Stage == recording.StageLive })
	if h.program() != recording.CoverScene {
		t.Fatalf("program %q at the start", h.program())
	}
	deadline := time.Now().Add(3 * time.Second)
	for h.program() != recording.MatchScene && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if h.program() != recording.MatchScene {
		t.Fatal("never switched to the match")
	}
}

func TestClosingFMSStopsTheRecording(t *testing.T) {
	h := start(t, nil)
	h.service.MatchLoaded("qm1", "", 1)
	h.waitFor("cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	h.stop()
	h.obs.Lock()
	recording, filename := h.obs.Recording, h.obs.Filename
	h.obs.Unlock()
	if recording || strings.Contains(filename, "qm1") {
		t.Fatalf("after closing: recording %v, file name %q", recording, filename)
	}
}

func TestAbortStopsTheRecording(t *testing.T) {
	h := start(t, nil)
	h.service.MatchLoaded("qm1", "", 1)
	h.waitFor("cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	h.service.MatchStarted()
	h.service.MatchEnded(true)
	h.waitFor("stopped", func(status recording.Status) bool { return status.Stage == recording.StageIdle && !status.Recording })
	if files, _ := h.service.Files(h.ctx); len(files) != 1 {
		t.Fatalf("files %+v", files)
	}
}

func TestRecordingStoppedInOBSIsReported(t *testing.T) {
	h := start(t, nil)
	h.service.MatchLoaded("qm1", "", 1)
	h.waitFor("cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	h.service.MatchStarted()
	h.waitFor("live", func(status recording.Status) bool { return status.Stage == recording.StageLive })
	h.obs.StopRecordingOutside()
	h.waitFor("warning", func(status recording.Status) bool {
		return status.Stage == recording.StageIdle && strings.Contains(status.Warning, "stopped in OBS")
	})
}

func TestApplyCanvas(t *testing.T) {
	h := start(t, nil)
	status := h.waitFor("video read", func(status recording.Status) bool { return status.Video != nil })
	if status.CanvasMatches {
		t.Fatal("1280x720 should not match")
	}
	h.obs.Lock()
	h.obs.Streaming = true
	h.obs.Unlock()
	if err := h.service.ApplyCanvas(h.ctx); !errors.Is(err, event.ErrConflict) {
		t.Fatalf("while streaming: %v", err)
	}
	h.obs.Lock()
	h.obs.Streaming = false
	h.obs.Unlock()
	if err := h.service.ApplyCanvas(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.waitFor("canvas", func(status recording.Status) bool { return status.CanvasMatches })
}

func TestWrongPasswordIsReported(t *testing.T) {
	h := start(t, nil)
	h.obs.Lock()
	h.obs.Password = "changed"
	h.obs.Unlock()
	// OBS restarting with a new password: the reconnect is refused.
	h.obs.DropConnections()
	h.waitFor("auth error", func(status recording.Status) bool {
		return !status.Connected && strings.Contains(status.Error, "password")
	})
}

func TestCoverLeftByACrashedFMSIsStopped(t *testing.T) {
	h := start(t, func(obs *fakeobs.Server) {
		obs.Scenes = append(obs.Scenes, recording.CoverScene)
		obs.Program = recording.CoverScene
		obs.Recording, obs.Paused = true, true
		obs.Filename = "2026tpe_qm3 %CCYY-%MM-%DD %hh-%mm-%ss"
	})
	h.obs.Lock()
	stillRecording, filename := h.obs.Recording, h.obs.Filename
	h.obs.Unlock()
	if stillRecording || filename != "%CCYY-%MM-%DD %hh-%mm-%ss" {
		t.Fatalf("recording %v, file name %q", stillRecording, filename)
	}
	h.service.MatchLoaded("qm4", "", 1)
	h.waitFor("cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
}

func TestOperatorsPausedRecordingIsLeftAlone(t *testing.T) {
	h := start(t, func(obs *fakeobs.Server) {
		obs.Recording, obs.Paused = true, true
		obs.Filename = "My show %CCYY"
	})
	h.obs.Lock()
	recording, filename := h.obs.Recording, h.obs.Filename
	h.obs.Unlock()
	if !recording || filename != "My show %CCYY" {
		t.Fatalf("recording %v, file name %q", recording, filename)
	}
}

func TestTurningRecordingOffStopsTheCover(t *testing.T) {
	h := start(t, nil)
	h.service.MatchLoaded("qm1", "", 1)
	h.waitFor("cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	settings, err := h.service.Settings(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.Enabled = false
	if err := h.service.SaveSettings(h.ctx, settings); err != nil {
		t.Fatal(err)
	}
	h.waitFor("disconnected", func(status recording.Status) bool { return !status.Connected })
	h.obs.Lock()
	recording := h.obs.Recording
	h.obs.Unlock()
	if recording {
		t.Fatal("OBS was left recording")
	}
}

func TestReconnectMidMatchKeepsRecording(t *testing.T) {
	h := start(t, nil)
	h.service.MatchLoaded("qm1", "", 1)
	h.waitFor("cover", func(status recording.Status) bool { return status.Stage == recording.StageReady })
	h.service.MatchStarted()
	h.waitFor("live", func(status recording.Status) bool { return status.Stage == recording.StageLive })
	settings, err := h.service.Settings(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.StopDelaySeconds = 2
	if err := h.service.SaveSettings(h.ctx, settings); err != nil {
		t.Fatal(err)
	}
	h.service.Reconnect()
	time.Sleep(300 * time.Millisecond)
	if status := h.service.Status(); status.Stage != recording.StageLive || !status.Recording {
		t.Fatalf("after reconnect: %+v", status)
	}
}
