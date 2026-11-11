// Package presentation decides what the audience display shows. Each display page
// follows this state, so one operator action changes every screen together.
package presentation

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrInvalid marks a request no operator may make.
var ErrInvalid = errors.New("invalid presentation")

// Mode is what the audience display shows.
type Mode string

const (
	ModeBlank             Mode = "blank"
	ModeLogo              Mode = "logo"
	ModePreview           Mode = "preview"
	ModeMatch             Mode = "match"
	ModeResults           Mode = "results"
	ModeBracket           Mode = "bracket"
	ModeRankings          Mode = "rankings"
	ModeAllianceSelection Mode = "alliance_selection"
	ModeBreak             Mode = "break"
	ModeMessage           Mode = "message"
	ModeAwards            Mode = "awards"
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

// Award says which award the awards screen shows, and whether its winner is out.
type Award struct {
	Key      string `json:"key"`
	Revealed bool   `json:"revealed"`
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
	Award          Award      `json:"award"`
	// Break is present while a break is running.
	Break *BreakTimer `json:"break,omitempty"`
}

// Service holds the presentation.
type Service struct {
	dwell time.Duration
	// resultHold is how long a posted score stays up before a planned break shows.
	resultHold time.Duration

	mu    sync.Mutex
	state State
	timer *time.Timer
	// breakTimer ends the running break.
	breakTimer *time.Timer
}

// New returns a Service starting on the logo. A zero dwell means the default.
func New(dwell time.Duration) *Service {
	if dwell == 0 {
		dwell = DefaultScoreDwell
	}
	return &Service{dwell: dwell, resultHold: ResultHoldBeforeBreak, state: State{Revision: 1, Audience: ModeLogo}}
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
	case ModeBlank, ModeLogo, ModePreview, ModeMatch, ModeBracket, ModeRankings,
		ModeAllianceSelection, ModeBreak, ModeMessage, ModeAwards:
	default:
		return fmt.Errorf("%w: mode %q cannot be chosen", ErrInvalid, mode)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.show(mode)
	return nil
}

// SetMessage changes the message text without changing the screen.
func (s *Service) SetMessage(message Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Message = message
	s.state.Revision++
}

// SetLowerThird changes the broadcast caption.
func (s *Service) SetLowerThird(lowerThird LowerThird) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.LowerThird = lowerThird
	s.state.Revision++
}

// SetAward chooses the award the awards screen shows.
func (s *Service) SetAward(award Award) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Award = award
	s.state.Revision++
}

// StartBreak begins a countdown, optionally showing it to the audience. When it runs out
// the timer stays up briefly at zero, then the screen returns to the logo.
func (s *Service) StartBreak(timer BreakTimer, show bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	defer s.mu.Unlock()
	s.state.Break = &timer
	if s.state.Audience != ModeResults {
		s.show(ModeBreak)
		s.armBreakEndLocked()
		return
	}
	s.state.Revision++
	s.armBreakEndLocked()
	var hold *time.Timer
	hold = time.AfterFunc(s.resultHold, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.timer == hold && s.state.Break != nil {
			s.show(ModeBreak)
		}
	})
	s.timer = hold
}

// ExtendBreak adds time to the running countdown.
func (s *Service) ExtendBreak(extra time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Break == nil {
		return fmt.Errorf("%w: no break is running", ErrInvalid)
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
	var pending *time.Timer
	pending = time.AfterFunc(remaining+s.dwell, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.breakTimer == pending {
			s.endBreakLocked()
		}
	})
	s.breakTimer = pending
}

// EndBreak stops a countdown early.
func (s *Service) EndBreak() {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	s.state.Break = nil
	s.state.Revision++
	if s.state.Audience == ModeBreak {
		s.show(ModeLogo)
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
	defer s.mu.Unlock()
	s.show(ModeMatch)
}

// MatchEnded clears the screen: at once after an abort, and after a short dwell
// on the final score otherwise.
func (s *Service) MatchEnded(aborted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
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
		defer s.mu.Unlock()
		// A newer choice already replaced this timer.
		if s.timer == timer {
			s.show(ModeBlank)
		}
	})
	s.timer = timer
}

// ResultPosted reveals a posted result.
func (s *Service) ResultPosted(matchKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.show(ModeResults)
	s.state.ResultMatchKey = matchKey
}
