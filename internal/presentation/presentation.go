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

// State is the current presentation. It is broadcast without login.
type State struct {
	// Revision increases with every change.
	Revision uint64  `json:"revision"`
	Audience Mode    `json:"audience"`
	Message  Message `json:"message"`
	// ResultMatchKey names the match the results screen shows.
	ResultMatchKey string `json:"resultMatchKey,omitempty"`
}

// Service holds the presentation.
type Service struct {
	dwell time.Duration

	mu    sync.Mutex
	state State
	timer *time.Timer
}

// New returns a Service starting on the logo. A zero dwell means the default.
func New(dwell time.Duration) *Service {
	if dwell == 0 {
		dwell = DefaultScoreDwell
	}
	return &Service{dwell: dwell, state: State{Revision: 1, Audience: ModeLogo}}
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
