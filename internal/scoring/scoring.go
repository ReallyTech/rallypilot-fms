// Package scoring holds the live score of the current match. It lives in memory
// behind its own lock, apart from the arena's control loop, so heavy referee
// input can never disturb match timing.
//
// Fouls and cards live here because they work the same in every game. Everything
// else about the score belongs to the event's season.Game.
package scoring

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/season"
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
var ErrInvalid = season.ErrInvalid

// ErrClosed marks a command sent when no score is open for editing.
var ErrClosed = errors.New("score not open")

// Alliance names one side of the field.
type Alliance = season.Alliance

const (
	Red  = season.Red
	Blue = season.Blue
)

// AllianceFouls counts the fouls one alliance committed.
type AllianceFouls struct {
	Minor int `json:"minor"`
	Major int `json:"major"`
}

// Fouls counts both alliances' fouls.
type Fouls struct {
	Red  AllianceFouls `json:"red"`
	Blue AllianceFouls `json:"blue"`
}

func (f *Fouls) alliance(a Alliance) (*AllianceFouls, error) {
	switch a {
	case Red:
		return &f.Red, nil
	case Blue:
		return &f.Blue, nil
	}
	return nil, fmt.Errorf("%w: unknown alliance %q", ErrInvalid, a)
}

// RuleCall is one foul on record with its rule number. It exists only when the
// event uses the game's rule module.
type RuleCall struct {
	Alliance Alliance `json:"alliance"`
	Major    bool     `json:"major"`
	Team     int      `json:"team,omitempty"`
	Rule     string   `json:"rule"`
}

// Document is the complete, storable score of a match.
type Document struct {
	Season    json.RawMessage `json:"season"`
	Fouls     Fouls           `json:"fouls"`
	RuleCalls []RuleCall      `json:"ruleCalls"`
	Cards     map[string]Card `json:"cards"`
	// RedDisqualified and BlueDisqualified are playoff outcomes of cards, settled
	// when the result is committed.
	RedDisqualified  bool `json:"redDisqualified"`
	BlueDisqualified bool `json:"blueDisqualified"`
}

// Live is the score as shown to displays and referees.
type Live struct {
	Open     bool   `json:"open"`
	MatchKey string `json:"matchKey,omitempty"`
	SeasonID string `json:"seasonId,omitempty"`
	// RuleModule says whether rule calls can be recorded for this match.
	RuleModule  bool            `json:"ruleModule"`
	State       json.RawMessage `json:"state"`
	Fouls       Fouls           `json:"fouls"`
	RuleCalls   []RuleCall      `json:"ruleCalls"`
	Cards       map[string]Card `json:"cards"`
	Red         AllianceTotals  `json:"red"`
	Blue        AllianceTotals  `json:"blue"`
	Confirmed   bool            `json:"confirmed"`
	ConfirmedBy string          `json:"confirmedBy,omitempty"`
}

// Session is the score of the match on the field.
type Session struct {
	mu      sync.Mutex
	open    bool
	key     string
	teams   map[int]Alliance
	carried map[int]bool
	rules   Rules
	// fieldScore survives Close so aborted matches can finish motor run-on.
	fieldScore  season.Score
	score       season.Score
	fouls       Fouls
	ruleCalls   []RuleCall
	cards       map[string]Card
	redDQ       bool
	blueDQ      bool
	confirmedBy string
}

// NewSession returns a Session with no match open.
func NewSession() *Session {
	return &Session{cards: map[string]Card{}}
}

// Begin opens a blank score. Carried lists teams already holding a yellow card,
// whose next yellow becomes a red.
func (s *Session) Begin(key string, red, blue [3]int, carried map[int]bool, rules Rules) error {
	score, err := rules.Game.NewScore(rules.Options)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = true
	s.key = key
	s.rules = rules
	s.score = score
	s.fieldScore = score
	s.fouls = Fouls{}
	s.ruleCalls = nil
	s.cards = map[string]Card{}
	s.redDQ, s.blueDQ = false, false
	s.setTeams(red, blue)
	s.carried = carried
	s.confirmedBy = ""
	return nil
}

// Restore reopens a saved draft for review after a restart.
func (s *Session) Restore(key string, red, blue [3]int, doc Document, carried map[int]bool, rules Rules, confirmedBy string) error {
	score, err := rules.Game.LoadScore(rules.Options, doc.Season)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = true
	s.key = key
	s.rules = rules
	s.score = score
	s.fieldScore = score
	s.fouls = doc.Fouls
	s.ruleCalls = slices.Clone(doc.RuleCalls)
	s.cards = map[string]Card{}
	for team, card := range doc.Cards {
		s.cards[team] = card
	}
	s.redDQ, s.blueDQ = doc.RedDisqualified, doc.BlueDisqualified
	s.setTeams(red, blue)
	s.carried = carried
	s.confirmedBy = confirmedBy
	return nil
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
	s.rules = Rules{}
	s.score = nil
	s.fouls = Fouls{}
	s.ruleCalls = nil
	s.cards = map[string]Card{}
	s.redDQ, s.blueDQ = false, false
	s.confirmedBy = ""
}

func (s *Session) copyCards() map[string]Card {
	cards := make(map[string]Card, len(s.cards))
	for team, card := range s.cards {
		cards[team] = card
	}
	return cards
}

// documentLocked builds a stored form of the current score.
func (s *Session) documentLocked() (Document, error) {
	doc := Document{
		Fouls:            s.fouls,
		RuleCalls:        slices.Clone(s.ruleCalls),
		Cards:            s.copyCards(),
		RedDisqualified:  s.redDQ,
		BlueDisqualified: s.blueDQ,
	}
	if s.score == nil {
		return doc, nil
	}
	state, err := json.Marshal(s.score)
	if err != nil {
		return Document{}, fmt.Errorf("encode score: %w", err)
	}
	doc.Season = state
	return doc, nil
}

// Live returns the current score with its totals.
func (s *Session) Live() Live {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := Live{
		Open:        s.open,
		MatchKey:    s.key,
		Fouls:       s.fouls,
		RuleCalls:   slices.Clone(s.ruleCalls),
		Cards:       s.copyCards(),
		Confirmed:   s.confirmedBy != "",
		ConfirmedBy: s.confirmedBy,
	}
	if s.score == nil {
		return live
	}
	// A plain struct of numbers and strings always encodes.
	live.State, _ = json.Marshal(s.score)
	live.SeasonID = s.rules.Game.Info().ID
	live.RuleModule = s.rules.RuleModule != nil
	totals := s.rules.totalsOf(s.score, s.fouls, s.ruleCalls, s.redDQ, s.blueDQ)
	live.Red, live.Blue = totals.Red, totals.Blue
	return live
}

// Document returns a copy safe to store.
func (s *Session) Document() (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.documentLocked()
}

// ApplySeason applies a season-specific command. Elapsed is the time since the
// match started. Hardware counts do not clear confirmation, because late scoring
// inside the grace period is expected; anything else does, because the head
// referee approved different numbers.
func (s *Session) ApplySeason(name string, a Alliance, args json.RawMessage, elapsed time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	if err := s.score.Apply(season.Command{
		Name: name, Alliance: a, Args: args, Elapsed: elapsed, Timeline: s.rules.Timeline,
	}); err != nil {
		return err
	}
	if !slices.Contains(s.rules.Game.Info().SensorCommands, name) {
		s.confirmedBy = ""
	}
	return nil
}

// AdjustFoul changes an alliance's count of minor or major fouls.
func (s *Session) AdjustFoul(a Alliance, major bool, delta int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	fouls, err := s.fouls.alliance(a)
	if err != nil {
		return err
	}
	count := &fouls.Minor
	if major {
		count = &fouls.Major
	}
	if *count+delta < 0 {
		return fmt.Errorf("%w: foul count cannot go below zero", ErrInvalid)
	}
	*count += delta
	s.confirmedBy = ""
	return nil
}

// AddRuleCall records a foul with its rule number and counts it.
func (s *Session) AddRuleCall(call RuleCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	if s.rules.RuleModule == nil {
		return fmt.Errorf("%w: this event does not use the rule module", ErrInvalid)
	}
	fouls, err := s.fouls.alliance(call.Alliance)
	if err != nil {
		return err
	}
	if call.Rule == "" {
		return fmt.Errorf("%w: a rule call needs a rule", ErrInvalid)
	}
	if count := countOf(fouls, call, s.rules.RuleModule); count != nil {
		*count++
	}
	s.ruleCalls = append(s.ruleCalls, call)
	s.confirmedBy = ""
	return nil
}

// RemoveRuleCall removes a rule call by its position, along with its count.
func (s *Session) RemoveRuleCall(index int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	if index < 0 || index >= len(s.ruleCalls) {
		return fmt.Errorf("%w: no rule call at %d", ErrInvalid, index)
	}
	call := s.ruleCalls[index]
	if s.rules.RuleModule != nil {
		fouls, err := s.fouls.alliance(call.Alliance)
		if err != nil {
			return err
		}
		if count := countOf(fouls, call, s.rules.RuleModule); count != nil && *count > 0 {
			*count--
		}
	}
	s.ruleCalls = slices.Delete(s.ruleCalls, index, index+1)
	s.confirmedBy = ""
	return nil
}

// countOf returns the counter a rule call belongs to, or nil when it gives no
// foul credit.
func countOf(fouls *AllianceFouls, call RuleCall, module season.RuleModule) *int {
	if call.Major {
		return &fouls.Major
	}
	if module.RuleEffect(call.Rule).NoMinorFoulPoints {
		return nil
	}
	return &fouls.Minor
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
	key := strconv.Itoa(team)
	if card == CardYellow && s.carried[team] {
		card = CardRed
	}
	if card == CardNone {
		delete(s.cards, key)
	} else {
		s.cards[key] = card
	}
	s.confirmedBy = ""
	return nil
}

// BeginTeleop tells the game teleop has started, returning the message for robots.
func (s *Session) BeginTeleop(redWinsTie bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.score == nil {
		return ""
	}
	return s.score.BeginTeleop(redWinsTie)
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

// FieldOutputs evaluates powered elements under the score lock.
func (s *Session) FieldOutputs(moment season.FieldMoment) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if elements, ok := s.fieldScore.(season.FieldElements); ok {
		return elements.FieldOutputs(moment)
	}
	return nil
}

// CounterCommands translates hardware readings under the score lock.
func (s *Session) CounterCommands(counters map[string]int) []season.CounterCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	if elements, ok := s.score.(season.FieldElements); ok {
		return elements.CounterCommands(counters)
	}
	return nil
}
