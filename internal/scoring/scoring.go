// Package scoring holds the live score of the current match. It lives in memory
// behind its own lock, apart from the arena's control loop, so heavy referee
// input can never disturb match timing.
package scoring

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
)

// Card is a penalty given to one team in one match.
type Card string

const (
	CardNone   Card = ""
	CardYellow Card = "yellow"
	CardRed    Card = "red"
	CardDQ     Card = "dq"
)

// ErrInvalid marks a score command with bad input.
var ErrInvalid = errors.New("invalid score command")

// ErrClosed marks a command sent when no score is open for editing.
var ErrClosed = errors.New("score not open")

// Alliance names one side of the field.
type Alliance string

const (
	Red  Alliance = "red"
	Blue Alliance = "blue"
)

// Document is the complete, storable score of a match.
type Document struct {
	Red   frc2026.AllianceScore `json:"red"`
	Blue  frc2026.AllianceScore `json:"blue"`
	Cards map[string]Card       `json:"cards"`
}

// Live is the score as shown to displays and referees.
type Live struct {
	Open        bool                  `json:"open"`
	MatchKey    string                `json:"matchKey,omitempty"`
	Red         frc2026.AllianceScore `json:"red"`
	Blue        frc2026.AllianceScore `json:"blue"`
	RedSummary  frc2026.Summary       `json:"redSummary"`
	BlueSummary frc2026.Summary       `json:"blueSummary"`
	Cards       map[string]Card       `json:"cards"`
	Confirmed   bool                  `json:"confirmed"`
	ConfirmedBy string                `json:"confirmedBy,omitempty"`
}

// Session is the score of the match on the field.
type Session struct {
	mu          sync.Mutex
	open        bool
	key         string
	teams       map[int]Alliance
	carried     map[int]bool
	doc         Document
	thresholds  frc2026.Thresholds
	timing      frc2026.Timing
	confirmedBy string
}

// NewSession returns a Session with no match open.
func NewSession() *Session {
	return &Session{thresholds: frc2026.DefaultThresholds(), timing: frc2026.DefaultTiming()}
}

// Begin opens a blank score. Carried lists teams already holding a yellow card,
// whose next yellow becomes a red.
func (s *Session) Begin(key string, red, blue [3]int, carried map[int]bool, thresholds frc2026.Thresholds) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = true
	s.key = key
	s.doc = Document{Cards: map[string]Card{}}
	s.setTeams(red, blue)
	s.carried = carried
	s.thresholds = thresholds
	s.confirmedBy = ""
}

// Restore reopens a saved draft for review after a restart.
func (s *Session) Restore(key string, red, blue [3]int, doc Document, carried map[int]bool, thresholds frc2026.Thresholds, confirmedBy string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = true
	s.key = key
	if doc.Cards == nil {
		doc.Cards = map[string]Card{}
	}
	s.doc = doc
	s.setTeams(red, blue)
	s.carried = carried
	s.thresholds = thresholds
	s.confirmedBy = confirmedBy
}

func (s *Session) setTeams(red, blue [3]int) {
	s.teams = map[int]Alliance{}
	for _, team := range red {
		if team != 0 {
			s.teams[team] = Red
		}
	}
	for _, team := range blue {
		if team != 0 {
			s.teams[team] = Blue
		}
	}
}

// Close ends editing and clears the score.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = false
	s.key = ""
	s.doc = Document{Cards: map[string]Card{}}
	s.confirmedBy = ""
}

// Live returns the current score with its totals.
func (s *Session) Live() Live {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := s.copyDoc()
	return Live{
		Open:        s.open,
		MatchKey:    s.key,
		Red:         doc.Red,
		Blue:        doc.Blue,
		RedSummary:  frc2026.Summarize(&doc.Red, &doc.Blue, s.thresholds),
		BlueSummary: frc2026.Summarize(&doc.Blue, &doc.Red, s.thresholds),
		Cards:       doc.Cards,
		Confirmed:   s.confirmedBy != "",
		ConfirmedBy: s.confirmedBy,
	}
}

// Document returns a copy safe to store.
func (s *Session) Document() Document {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyDoc()
}

func (s *Session) copyDoc() Document {
	doc := s.doc
	doc.Red.Fouls = append([]frc2026.Foul(nil), s.doc.Red.Fouls...)
	doc.Blue.Fouls = append([]frc2026.Foul(nil), s.doc.Blue.Fouls...)
	doc.Cards = make(map[string]Card, len(s.doc.Cards))
	for team, card := range s.doc.Cards {
		doc.Cards[team] = card
	}
	return doc
}

func (s *Session) alliance(a Alliance) (*frc2026.AllianceScore, error) {
	if !s.open {
		return nil, ErrClosed
	}
	switch a {
	case Red:
		return &s.doc.Red, nil
	case Blue:
		return &s.doc.Blue, nil
	}
	return nil, fmt.Errorf("%w: unknown alliance %q", ErrInvalid, a)
}

// edit applies a change. Any edit clears confirmation, because the head referee
// approved different numbers.
func (s *Session) edit(a Alliance, change func(*frc2026.AllianceScore) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	score, err := s.alliance(a)
	if err != nil {
		return err
	}
	if err := change(score); err != nil {
		return err
	}
	s.confirmedBy = ""
	return nil
}

// SetTower records one robot's tower level at the end of auto or the match.
func (s *Session) SetTower(a Alliance, endgame bool, robot int, level frc2026.TowerLevel) error {
	switch level {
	case frc2026.TowerNone, frc2026.TowerLevel1, frc2026.TowerLevel2, frc2026.TowerLevel3:
	default:
		return fmt.Errorf("%w: unknown tower level %q", ErrInvalid, level)
	}
	if robot < 0 || robot > 2 {
		return fmt.Errorf("%w: robot must be 0 to 2", ErrInvalid)
	}
	return s.edit(a, func(score *frc2026.AllianceScore) error {
		if endgame {
			score.EndgameTower[robot] = level
		} else {
			score.AutoTower[robot] = level
		}
		return nil
	})
}

// AdjustFuel applies a manual correction to one shift. The sensor count is left
// alone so later sensor updates cannot erase the correction.
func (s *Session) AdjustFuel(a Alliance, shift frc2026.Shift, delta int) error {
	if shift < 0 || shift >= frc2026.ShiftCount {
		return fmt.Errorf("%w: unknown shift %d", ErrInvalid, shift)
	}
	return s.edit(a, func(score *frc2026.AllianceScore) error {
		score.FuelAdjust[shift] += delta
		return nil
	})
}

// SetFuelSensor applies a cumulative hardware count. Sensor updates do not clear
// confirmation: late fuel inside the grace period is expected.
func (s *Session) SetFuelSensor(a Alliance, total int, elapsed time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	score, err := s.alliance(a)
	if err != nil {
		return err
	}
	score.ApplySensorCount(total, elapsed, s.timing)
	return nil
}

// AddFoul records a foul committed by the alliance.
func (s *Session) AddFoul(a Alliance, foul frc2026.Foul) error {
	return s.edit(a, func(score *frc2026.AllianceScore) error {
		score.Fouls = append(score.Fouls, foul)
		return nil
	})
}

// RemoveFoul removes a foul by its position.
func (s *Session) RemoveFoul(a Alliance, index int) error {
	return s.edit(a, func(score *frc2026.AllianceScore) error {
		if index < 0 || index >= len(score.Fouls) {
			return fmt.Errorf("%w: no foul at %d", ErrInvalid, index)
		}
		score.Fouls = append(score.Fouls[:index], score.Fouls[index+1:]...)
		return nil
	})
}

// SetCard assigns a team's card. A team already carrying a yellow card gets a
// red when given another yellow.
func (s *Session) SetCard(team int, card Card) error {
	switch card {
	case CardNone, CardYellow, CardRed, CardDQ:
	default:
		return fmt.Errorf("%w: unknown card %q", ErrInvalid, card)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	if _, ok := s.teams[team]; !ok {
		return fmt.Errorf("%w: team %d is not in this match", ErrInvalid, team)
	}
	key := fmt.Sprint(team)
	if card == CardYellow && s.carried[team] {
		card = CardRed
	}
	if card == CardNone {
		delete(s.doc.Cards, key)
	} else {
		s.doc.Cards[key] = card
	}
	s.confirmedBy = ""
	return nil
}

// DecideAutoWinner fixes which alliance won auto, and so whose hub is active in
// which shift, returning the game data for robots.
func (s *Session) DecideAutoWinner(redWinsTie bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	redWon := frc2026.DecideAutoWinner(&s.doc.Red, &s.doc.Blue, redWinsTie)
	s.doc.Red.WonAuto = redWon
	s.doc.Blue.WonAuto = !redWon
	return frc2026.GameData(redWon)
}

// Confirm records the head referee's approval of the current numbers.
func (s *Session) Confirm(actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	s.confirmedBy = actor
	return nil
}

// ConfirmedBy returns who approved the current numbers, if anyone.
func (s *Session) ConfirmedBy() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.confirmedBy
}
