// Package presentation decides what the audience display shows. Each display page
// follows this state, so one operator action changes every screen together.
package presentation

import (
	"errors"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"sync"
	"time"
)

// ErrInvalid marks a request no operator may make.
var ErrInvalid = errors.New("invalid presentation")

// Mode is what the audience display shows.
type Mode string

const (
	ModeBlank Mode = "blank"
	ModeLogo  Mode = "logo"
	// ModeLogoBackdrop shows the logo over a full background that hides the video.
	ModeLogoBackdrop Mode = "logo_backdrop"
	ModePreview      Mode = "preview"
	// ModePreviewHalf shows the preview in the lower half only, leaving the upper
	// half of the video for a camera.
	ModePreviewHalf       Mode = "preview_half"
	ModeMatch             Mode = "match"
	ModeResults           Mode = "results"
	ModeBracket           Mode = "bracket"
	ModeRankings          Mode = "rankings"
	ModeAllianceSelection Mode = "alliance_selection"
	ModeBreak             Mode = "break"
	ModeMessage           Mode = "message"
)

// StationMode is what the screens at the driver stations show, as in Cheesy Arena.
type StationMode string

const (
	// StationMatch shows each station's team, its connection and the clock.
	StationMatch StationMode = "match"
	// StationBreak shows the break countdown.
	StationBreak StationMode = "break"
	// StationLogo shows the event logo, for awards.
	StationLogo  StationMode = "logo"
	StationBlank StationMode = "blank"
	// StationFieldReset tells teams the field is reset and they may collect
	// their robots.
	StationFieldReset StationMode = "field_reset"
	// StationVolunteers calls field staff in to count and clear the field.
	StationVolunteers StationMode = "volunteers"
)

// DefaultScoreDwell is how long the final score stays up before the screen clears.
// The score can still change during review, so it must not linger.
const DefaultScoreDwell = 3 * time.Second

// Message is the text the message screen shows.
type Message struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
}

// LowerThird is the caption a broadcast shows over the video.
type LowerThird struct {
	Visible  bool   `json:"visible"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
}

// BreakTimer is a countdown shown between matches.
type BreakTimer struct {
	EndsAtMs int64  `json:"endsAtMs"`
	Label    string `json:"label"`
	// NextMatchKey names the match coming after the break, if known.
	NextMatchKey string `json:"nextMatchKey,omitempty"`
}

// State is the current presentation. It is broadcast without login.
type State struct {
	// Revision increases with every change.
	Revision uint64  `json:"revision"`
	Audience Mode    `json:"audience"`
	Message  Message `json:"message"`
	// ResultMatchKey names the match the results screen shows.
	ResultMatchKey string     `json:"resultMatchKey,omitempty"`
	LowerThird     LowerThird `json:"lowerThird"`
	// Break is present while a break is running.
	Break *BreakTimer `json:"break,omitempty"`
	// Station is what the driver station screens show.
	Station StationMode `json:"station"`
}

// AutoSwitch says which match events change the audience display by themselves,
// and how long a score stays up before the next screen takes over.
type AutoSwitch struct {
	OnMatchStart   bool `json:"onMatchStart"`
	OnMatchEnd     bool `json:"onMatchEnd"`
	OnResultPost   bool `json:"onResultPost"`
	OnPlannedBreak bool `json:"onPlannedBreak"`
	// OnMatchLoad shows the next match's preview once it loads.
	OnMatchLoad bool `json:"onMatchLoad"`
	// LoadPreview is the preview loading a match shows: full page or half page.
	// Rules saved before it existed have none and mean the full page.
	LoadPreview Mode `json:"loadPreview,omitempty"`
	// AfterBreak is the screen shown when a break ends: the logo or a preview.
	AfterBreak Mode `json:"afterBreak"`
	// ScoreDwellSeconds is how long the final score stays up after a match ends.
	ScoreDwellSeconds int `json:"scoreDwellSeconds"`
	// ResultHoldSeconds is how long a posted result stays up before a planned
	// break or the next match's preview takes over.
	ResultHoldSeconds int `json:"resultHoldSeconds"`
}

const (
	maxScoreDwellSeconds = 60
	maxResultHoldSeconds = 600
)

// DefaultAutoSwitch follows Cheesy Arena: every switch on except showing the
// preview on load, and the preview after a break.
func DefaultAutoSwitch() AutoSwitch {
	return AutoSwitch{
		OnMatchStart:      true,
		OnMatchEnd:        true,
		OnResultPost:      true,
		OnPlannedBreak:    true,
		LoadPreview:       ModePreview,
		AfterBreak:        ModePreview,
		ScoreDwellSeconds: int(DefaultScoreDwell / time.Second),
		ResultHoldSeconds: int(ResultHoldBeforeBreak / time.Second),
	}
}

// Validate refuses rules the screens cannot follow.
func (a AutoSwitch) Validate() error {
	switch a.AfterBreak {
	case ModeLogo, ModeLogoBackdrop, ModePreview, ModePreviewHalf:
	default:
		return messages.Wrap(ErrInvalid, "audience.after_break")
	}
	switch a.LoadPreview {
	case "", ModePreview, ModePreviewHalf:
	default:
		return messages.Wrap(ErrInvalid, "audience.load_preview")
	}
	if a.ScoreDwellSeconds < 0 || a.ScoreDwellSeconds > maxScoreDwellSeconds {
		return messages.Wrap(ErrInvalid, "audience.final_score_time", "max", maxScoreDwellSeconds)
	}
	if a.ResultHoldSeconds < 0 || a.ResultHoldSeconds > maxResultHoldSeconds {
		return messages.Wrap(ErrInvalid, "audience.result_hold", "max", maxResultHoldSeconds)
	}
	return nil
}

// loadPreview is the preview a match load shows.
func (a AutoSwitch) loadPreview() Mode {
	if a.LoadPreview == ModePreviewHalf {
		return ModePreviewHalf
	}
	return ModePreview
}

// Service holds the presentation.
type Service struct {
	// OnChange, when set, hears which display topic changed: audienceMode or
	// lowerThird. It runs after the lock is released, timers included.
	OnChange func(string)
	// OnBreak, when set, hears a break countdown start or change, with the seconds
	// left, and run out; a break ended early is not reported as ended. It runs
	// under the lock, so it must return at once.
	OnBreak func(running bool, seconds int)
	// notifiedRevision and notifiedLowerThird are what OnChange last heard about.
	notifiedRevision   uint64
	notifiedLowerThird LowerThird
	dwell              time.Duration
	// resultHold is how long a posted score stays up before a planned break or
	// the next preview shows.
	resultHold time.Duration
	rules      AutoSwitch

	mu    sync.Mutex
	state State
	timer *time.Timer
	// breakTimer ends the running break.
	breakTimer *time.Timer
}

// New returns a Service starting blank with the default rules. A zero
// dwell means the default.
func New(dwell time.Duration) *Service {
	if dwell == 0 {
		dwell = DefaultScoreDwell
	}
	return &Service{
		notifiedRevision: 1,
		dwell:            dwell,
		resultHold:       ResultHoldBeforeBreak,
		rules:            DefaultAutoSwitch(),
		state:            State{Revision: 1, Audience: ModeBlank, Station: StationMatch},
	}
}

// AutoSwitch returns the rules in use.
func (s *Service) AutoSwitch() AutoSwitch {
	s.mu.Lock()
	defer s.mu.Unlock()
	rules := s.rules
	rules.LoadPreview = rules.loadPreview()
	rules.ScoreDwellSeconds = int(s.dwell / time.Second)
	rules.ResultHoldSeconds = int(s.resultHold / time.Second)
	return rules
}

// SetAutoSwitch replaces the rules. They apply from the next match event.
func (s *Service) SetAutoSwitch(rules AutoSwitch) error {
	if err := rules.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.rules = rules
	s.dwell = time.Duration(rules.ScoreDwellSeconds) * time.Second
	s.resultHold = time.Duration(rules.ResultHoldSeconds) * time.Second
	return nil
}

// State returns the current presentation.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// show changes the mode and cancels a pending clear, since the newest choice wins.
func (s *Service) show(mode Mode) {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.state.Audience = mode
	s.state.Revision++
}

// SetAudience is an operator's choice. The results screen is excluded: it only
// follows posting a result, so results can never be revealed by hand.
func (s *Service) SetAudience(mode Mode) error {
	switch mode {
	case ModeBlank, ModeLogo, ModeLogoBackdrop, ModePreview, ModePreviewHalf, ModeMatch, ModeBracket, ModeRankings,
		ModeAllianceSelection, ModeBreak, ModeMessage, ModeResults:
	default:
		return messages.Wrap(ErrInvalid, "audience.mode_not_allowed", "mode", mode)
	}
	s.mu.Lock()
	defer s.unlockAndNotify()
	// Results can be shown again by hand, but only once a match has been posted to show.
	if mode == ModeResults && s.state.ResultMatchKey == "" {
		return messages.Wrap(ErrInvalid, "audience.no_result")
	}
	s.show(mode)
	return nil
}

// SetMessage changes the message text without changing the screen.
func (s *Service) SetMessage(message Message) {
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.state.Message = message
	s.state.Revision++
}

// SetLowerThird changes the broadcast caption.
func (s *Service) SetLowerThird(lowerThird LowerThird) {
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.state.LowerThird = lowerThird
	s.state.Revision++
}

// StartBreak begins a countdown, optionally showing it to the audience. When it runs out
// the timer stays up briefly at zero, then the screen returns to the logo.
func (s *Service) StartBreak(timer BreakTimer, show bool) {
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.state.Break = &timer
	if show {
		s.show(ModeBreak)
	} else {
		s.state.Revision++
	}
	s.armBreakEndLocked()
}

// ResultHoldBeforeBreak is how long a just-posted score stays up before a planned
// break that started with it takes over the audience display.
const ResultHoldBeforeBreak = 15 * time.Second

// PlannedBreakStarted begins a break planned before the next match. A score that
// was just posted stays up for a while first; any operator choice in the meantime
// keeps the screen they chose.
func (s *Service) PlannedBreakStarted(seconds int, label, nextMatchKey string) {
	timer := BreakTimer{
		EndsAtMs:     time.Now().Add(time.Duration(seconds) * time.Second).UnixMilli(),
		Label:        label,
		NextMatchKey: nextMatchKey,
	}
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.state.Break = &timer
	s.armBreakEndLocked()
	if !s.rules.OnPlannedBreak {
		s.state.Revision++
		return
	}
	s.showAfterResultLocked(ModeBreak)
}

// showAfterResultLocked shows a screen, but lets a result that is on screen stay
// up for the hold time first. An operator choice in the meantime wins.
func (s *Service) showAfterResultLocked(mode Mode) {
	if s.state.Audience != ModeResults {
		s.show(mode)
		return
	}
	s.state.Revision++
	if s.timer != nil {
		s.timer.Stop()
	}
	var hold *time.Timer
	hold = time.AfterFunc(s.resultHold, func() {
		s.mu.Lock()
		defer s.unlockAndNotify()
		if s.timer == hold && (mode != ModeBreak || s.state.Break != nil) {
			s.show(mode)
		}
	})
	s.timer = hold
}

// MatchLoaded shows the loaded match's preview when that rule is on. A running
// break keeps the screen; the preview follows when the break ends.
func (s *Service) MatchLoaded() {
	s.mu.Lock()
	defer s.unlockAndNotify()
	// A countdown already running keeps them on it; a planned break that starts
	// with the load switches them on to its countdown.
	if s.state.Break == nil {
		s.setStationLocked(StationMatch)
	}
	if !s.rules.OnMatchLoad || s.state.Break != nil {
		return
	}
	s.showAfterResultLocked(s.rules.loadPreview())
}

// ExtendBreak adds time to the running countdown.
func (s *Service) ExtendBreak(extra time.Duration) error {
	s.mu.Lock()
	defer s.unlockAndNotify()
	if s.state.Break == nil {
		return messages.Wrap(ErrInvalid, "audience.no_break")
	}
	ends := time.UnixMilli(s.state.Break.EndsAtMs)
	// A countdown already at zero restarts from now.
	if now := time.Now(); ends.Before(now) {
		ends = now
	}
	extended := *s.state.Break
	extended.EndsAtMs = ends.Add(extra).UnixMilli()
	s.state.Break = &extended
	s.state.Revision++
	s.armBreakEndLocked()
	return nil
}

// armBreakEndLocked (re)schedules the end of the running break: the timer stays up
// briefly at zero, then the break ends.
func (s *Service) armBreakEndLocked() {
	if s.breakTimer != nil {
		s.breakTimer.Stop()
	}
	remaining := time.Until(time.UnixMilli(s.state.Break.EndsAtMs))
	s.setStationLocked(StationBreak)
	if s.OnBreak != nil {
		s.OnBreak(true, int(max(remaining, 0).Round(time.Second)/time.Second))
	}
	var pending *time.Timer
	pending = time.AfterFunc(remaining+s.dwell, func() {
		s.mu.Lock()
		defer s.unlockAndNotify()
		if s.breakTimer == pending {
			s.endBreakLocked()
		}
	})
	s.breakTimer = pending
}

// breakEndSlackMs lets an operator end a countdown in its last second and still
// have it count as run out.
const breakEndSlackMs = 1000

// SetStation is an operator's choice for the driver station screens.
func (s *Service) SetStation(mode StationMode) error {
	switch mode {
	case StationMatch, StationBreak, StationLogo, StationBlank, StationFieldReset, StationVolunteers:
	default:
		return messages.Wrap(ErrInvalid, "station.invalid_mode")
	}
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.setStationLocked(mode)
	return nil
}

// FieldSignalChanged follows the field reset or volunteer light: the station
// screens show the signal while it is on and the match once it is off.
func (s *Service) FieldSignalChanged(mode StationMode, on bool) {
	s.mu.Lock()
	defer s.unlockAndNotify()
	switch {
	case on:
		s.setStationLocked(mode)
	case s.state.Station == mode:
		s.setStationLocked(StationMatch)
	}
}

func (s *Service) setStationLocked(mode StationMode) {
	if s.state.Station == mode {
		return
	}
	s.state.Station = mode
	s.state.Revision++
}

// EndBreak stops a countdown early.
func (s *Service) EndBreak() {
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.endBreakLocked()
}

func (s *Service) endBreakLocked() {
	if s.breakTimer != nil {
		s.breakTimer.Stop()
		s.breakTimer = nil
	}
	if s.state.Break == nil {
		return
	}
	// Only a countdown that ran out counts as ended for OnBreak: Nexus refuses
	// to move queuing on for a break cut short, as Cheesy Arena never reports one.
	ranOut := time.Now().UnixMilli() >= s.state.Break.EndsAtMs-breakEndSlackMs
	s.state.Break = nil
	s.state.Revision++
	if s.state.Station == StationBreak {
		s.setStationLocked(StationMatch)
	}
	if s.OnBreak != nil && ranOut {
		s.OnBreak(false, 0)
	}
	if s.state.Audience == ModeBreak {
		s.show(s.rules.AfterBreak)
	}
}

// BreakRunning reports whether a countdown has time left, which holds the next match.
func (s *Service) BreakRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Break != nil && time.Now().UnixMilli() < s.state.Break.EndsAtMs
}

// MatchStarted shows the match screen.
func (s *Service) MatchStarted() {
	s.mu.Lock()
	defer s.unlockAndNotify()
	s.setStationLocked(StationMatch)
	if s.rules.OnMatchStart {
		s.show(ModeMatch)
	}
}

// MatchEnded clears the screen: at once after an abort, and after a short dwell
// on the final score otherwise.
func (s *Service) MatchEnded(aborted bool) {
	s.mu.Lock()
	defer s.unlockAndNotify()
	if !s.rules.OnMatchEnd {
		return
	}
	if aborted {
		s.show(ModeBlank)
		return
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(s.dwell, func() {
		s.mu.Lock()
		defer s.unlockAndNotify()
		// A newer choice already replaced this timer.
		if s.timer == timer {
			s.show(ModeBlank)
		}
	})
	s.timer = timer
}

// ResultPosted reveals a posted result, or only records which result is
// newest when that rule is off.
func (s *Service) ResultPosted(matchKey string) {
	s.mu.Lock()
	defer s.unlockAndNotify()
	if s.rules.OnResultPost {
		s.show(ModeResults)
	} else {
		s.state.Revision++
	}
	s.state.ResultMatchKey = matchKey
}

// unlockAndNotify releases the lock, then tells OnChange what changed while it
// was held. Calling OnChange outside the lock lets it read State without deadlock.
func (s *Service) unlockAndNotify() {
	changed := s.state.Revision != s.notifiedRevision
	lowerThirdChanged := s.state.LowerThird != s.notifiedLowerThird
	s.notifiedRevision = s.state.Revision
	s.notifiedLowerThird = s.state.LowerThird
	callback := s.OnChange
	s.mu.Unlock()
	if callback != nil && changed {
		callback("audienceMode")
	}
	if callback != nil && lowerThirdChanged {
		callback("lowerThird")
	}
}
