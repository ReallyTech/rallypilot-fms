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

// ErrConfirmed means the head referee has approved the numbers, which stay as
// they are until the head referee withdraws the approval.
var ErrConfirmed = errors.New("score confirmed")

// Alliance names one side of the field.
type Alliance = season.Alliance

const (
	Red  = season.Red
	Blue = season.Blue
)

// maxRuleLength keeps a typed rule number to something a rule number could be.
const maxRuleLength = 16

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

func (f *Fouls) alliance(a Alliance) *AllianceFouls {
	if a == Blue {
		return &f.Blue
	}
	return &f.Red
}

func checkAlliance(a Alliance) error {
	if a != Red && a != Blue {
		return fmt.Errorf("%w: unknown alliance %q", ErrInvalid, a)
	}
	return nil
}

// Foul is one foul called in a match, a row on the referees' list. The team and
// the rule are optional and may be filled in later. A rule only means something
// when the event uses the game's rule module.
type Foul struct {
	ID       int      `json:"id"`
	Alliance Alliance `json:"alliance"`
	Major    bool     `json:"major"`
	Team     int      `json:"team,omitempty"`
	Rule     string   `json:"rule,omitempty"`
	FoulCall
}

// FoulCall says who called a foul and when, so the head referee knows whom to ask.
type FoulCall struct {
	// CalledBy is the account that called it; empty for fouls from before this was kept.
	CalledBy string `json:"calledBy,omitempty"`
	// MatchSec is how far into the match it was called; nil when called after the match.
	MatchSec *int `json:"matchSec,omitempty"`
}

// FoulChange is a referee's edit to a foul already on the list.
type FoulChange struct {
	Major bool
	Team  int
	Rule  string
}

// countFouls tallies the list. A minor call of a rule that gives no foul credit is
// on the record but not counted.
func countFouls(list []Foul, module season.RuleModule) Fouls {
	var fouls Fouls
	for _, foul := range list {
		count := fouls.alliance(foul.Alliance)
		switch {
		case foul.Major:
			count.Major++
		case module != nil && foul.Rule != "" && module.RuleEffect(foul.Rule).NoMinorFoulPoints:
		default:
			count.Minor++
		}
	}
	return fouls
}

// normalizeFouls numbers a stored list and fills in rows for counts kept from
// before every foul was its own row, so old results keep their foul points.
func normalizeFouls(list []Foul, stored Fouls, module season.RuleModule) []Foul {
	list = slices.Clone(list)
	next := 1
	for _, foul := range list {
		next = max(next, foul.ID+1)
	}
	for i := range list {
		if list[i].ID == 0 {
			list[i].ID = next
			next++
		}
	}
	counted := countFouls(list, module)
	for _, alliance := range []Alliance{Red, Blue} {
		want, have := *stored.alliance(alliance), *counted.alliance(alliance)
		for range want.Minor - have.Minor {
			list = append(list, Foul{ID: next, Alliance: alliance})
			next++
		}
		for range want.Major - have.Major {
			list = append(list, Foul{ID: next, Alliance: alliance, Major: true})
			next++
		}
	}
	return list
}

// Document is the complete, storable score of a match.
type Document struct {
	Season json.RawMessage `json:"season"`
	// Fouls is counted from FoulList and kept for readers of stored results.
	Fouls    Fouls           `json:"fouls"`
	FoulList []Foul          `json:"foulList"`
	Cards    map[string]Card `json:"cards"`
	// RedDisqualified and BlueDisqualified are playoff outcomes of cards, settled
	// when the result is committed.
	RedDisqualified  bool `json:"redDisqualified"`
	BlueDisqualified bool `json:"blueDisqualified"`
}

// PanelCount is how many scoring tablets of one alliance are connected, and how
// many of them have submitted their score for this match.
type PanelCount struct {
	Connected int `json:"connected"`
	Submitted int `json:"submitted"`
}

// PanelCounts covers both alliances' scoring tablets.
type PanelCounts struct {
	Red  PanelCount `json:"red"`
	Blue PanelCount `json:"blue"`
}

// Waiting reports whether a connected scoring tablet has not submitted yet.
func (c PanelCounts) Waiting() bool {
	return c.Red.Submitted < c.Red.Connected || c.Blue.Submitted < c.Blue.Connected
}

// Live is the score as shown to displays and referees.
type Live struct {
	Open     bool   `json:"open"`
	MatchKey string `json:"matchKey,omitempty"`
	SeasonID string `json:"seasonId,omitempty"`
	// RuleModule says whether fouls can carry a rule for this match.
	RuleModule bool            `json:"ruleModule"`
	State      json.RawMessage `json:"state"`
	Fouls      Fouls           `json:"fouls"`
	FoulList   []Foul          `json:"foulList"`
	Cards      map[string]Card `json:"cards"`
	// Carried lists the teams of this match holding a yellow card from an earlier
	// match, whose next yellow becomes a red.
	Carried     []int          `json:"carried"`
	Red         AllianceTotals `json:"red"`
	Blue        AllianceTotals `json:"blue"`
	Confirmed   bool           `json:"confirmed"`
	ConfirmedBy string         `json:"confirmedBy,omitempty"`
	Panels      PanelCounts    `json:"panels"`
}

// Panel is one connected scoring tablet. Its submission lasts until the next
// match opens.
type Panel struct {
	alliance  Alliance
	submitted bool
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
	fieldScore season.Score
	score      season.Score
	fouls      []Foul
	nextFoulID int
	cards      map[string]Card
	// reviewing is set once the match has ended, when cards start to count in the totals.
	reviewing   bool
	redDQ       bool
	blueDQ      bool
	confirmedBy string
	// panels outlive matches: a tablet stays connected from one match to the next.
	panels map[*Panel]struct{}
}

// NewSession returns a Session with no match open.
func NewSession() *Session {
	return &Session{cards: map[string]Card{}, panels: map[*Panel]struct{}{}}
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
	s.fouls = nil
	s.nextFoulID = 1
	s.cards = map[string]Card{}
	s.redDQ, s.blueDQ = false, false
	s.setTeams(red, blue)
	s.carried = carried
	s.reviewing = false
	s.confirmedBy = ""
	s.clearSubmissions()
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
	s.fouls = normalizeFouls(doc.FoulList, doc.Fouls, rules.RuleModule)
	s.nextFoulID = 1
	for _, foul := range s.fouls {
		s.nextFoulID = max(s.nextFoulID, foul.ID+1)
	}
	s.cards = map[string]Card{}
	for team, card := range doc.Cards {
		s.cards[team] = card
	}
	s.reviewing = true
	s.redDQ, s.blueDQ = doc.RedDisqualified, doc.BlueDisqualified
	s.setTeams(red, blue)
	s.carried = carried
	s.confirmedBy = confirmedBy
	s.clearSubmissions()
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
	s.fouls = nil
	s.cards = map[string]Card{}
	s.redDQ, s.blueDQ = false, false
	s.confirmedBy = ""
	s.clearSubmissions()
}

// disqualifiedLocked reports which alliances the cards disqualify. In playoffs a
// red card or disqualification on any team does, once the match has ended: until
// then the score on the audience screen must not drop to zero. Otherwise only the
// flags of a restored result count.
func (s *Session) disqualifiedLocked() (red, blue bool) {
	if !s.rules.AllianceCards || !s.reviewing {
		return s.redDQ, s.blueDQ
	}
	for team, alliance := range s.teams {
		card := s.cards[strconv.Itoa(team)]
		if card != CardRed && card != CardDQ {
			continue
		}
		if alliance == Red {
			red = true
		} else {
			blue = true
		}
	}
	return red, blue
}

// BeginReview marks the match as ended, so playoff cards count in the totals.
func (s *Session) BeginReview() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviewing = true
}

// carriedTeams lists the teams of this match that carry a yellow card, in order.
func (s *Session) carriedTeams() []int {
	teams := []int{}
	for team := range s.teams {
		if s.carried[team] {
			teams = append(teams, team)
		}
	}
	slices.Sort(teams)
	return teams
}

func (s *Session) copyCards() map[string]Card {
	cards := make(map[string]Card, len(s.cards))
	for team, card := range s.cards {
		cards[team] = card
	}
	return cards
}

func (s *Session) foulCounts() Fouls {
	return countFouls(s.fouls, s.rules.RuleModule)
}

// documentLocked builds a stored form of the current score.
func (s *Session) documentLocked() (Document, error) {
	doc := Document{
		Fouls:    s.foulCounts(),
		FoulList: slices.Clone(s.fouls),
		Cards:    s.copyCards(),
	}
	doc.RedDisqualified, doc.BlueDisqualified = s.disqualifiedLocked()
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
	fouls := s.foulCounts()
	live := Live{
		Open:        s.open,
		MatchKey:    s.key,
		Fouls:       fouls,
		FoulList:    slices.Clone(s.fouls),
		Cards:       s.copyCards(),
		Carried:     s.carriedTeams(),
		Confirmed:   s.confirmedBy != "",
		ConfirmedBy: s.confirmedBy,
		Panels:      s.panelCounts(),
	}
	if s.score == nil {
		return live
	}
	// A plain struct of numbers and strings always encodes.
	live.State, _ = json.Marshal(s.score)
	live.SeasonID = s.rules.Game.Info().ID
	live.RuleModule = s.rules.RuleModule != nil
	redDQ, blueDQ := s.disqualifiedLocked()
	totals := s.rules.totalsOf(s.score, fouls, s.fouls, redDQ, blueDQ)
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
// match started. Hardware counts still go in after confirmation, because late
// scoring inside the grace period is expected; anything else waits until the
// head referee withdraws the approval.
func (s *Session) ApplySeason(name string, a Alliance, args json.RawMessage, elapsed time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	sensor := slices.Contains(s.rules.Game.Info().SensorCommands, name)
	if s.confirmedBy != "" && !sensor {
		return ErrConfirmed
	}
	if err := s.score.Apply(season.Command{
		Name: name, Alliance: a, Args: args, Elapsed: elapsed, Timeline: s.rules.Timeline,
	}); err != nil {
		return err
	}
	return nil
}

// AddFoul puts a new foul at the end of the list and returns its ID.
func (s *Session) AddFoul(a Alliance, major bool) (int, error) {
	return s.AddCalledFoul(a, major, FoulCall{})
}

// AddCalledFoul is AddFoul for a foul whose caller and time are known.
func (s *Session) AddCalledFoul(a Alliance, major bool, call FoulCall) (int, error) {
	if err := checkAlliance(a); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkEditable(); err != nil {
		return 0, err
	}
	id := s.nextFoulID
	s.nextFoulID++
	s.fouls = append(s.fouls, Foul{ID: id, Alliance: a, Major: major, FoulCall: call})
	return id, nil
}

// UpdateFoul changes a foul's kind, team or rule. The team must be on the
// fouling alliance, and a rule needs the rule module.
func (s *Session) UpdateFoul(id int, change FoulChange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkEditable(); err != nil {
		return err
	}
	index := slices.IndexFunc(s.fouls, func(foul Foul) bool { return foul.ID == id })
	if index < 0 {
		return fmt.Errorf("%w: no foul %d", ErrInvalid, id)
	}
	foul := &s.fouls[index]
	if change.Team != 0 && s.teams[change.Team] != foul.Alliance {
		return fmt.Errorf("%w: team %d is not on the fouling alliance", ErrInvalid, change.Team)
	}
	if change.Rule != "" && s.rules.RuleModule == nil {
		return fmt.Errorf("%w: this event does not use the rule module", ErrInvalid)
	}
	if len(change.Rule) > maxRuleLength {
		return fmt.Errorf("%w: rule number too long", ErrInvalid)
	}
	foul.Major, foul.Team, foul.Rule = change.Major, change.Team, change.Rule
	return nil
}

// RemoveFoul deletes a foul from the list.
func (s *Session) RemoveFoul(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkEditable(); err != nil {
		return err
	}
	index := slices.IndexFunc(s.fouls, func(foul Foul) bool { return foul.ID == id })
	if index < 0 {
		return fmt.Errorf("%w: no foul %d", ErrInvalid, id)
	}
	s.fouls = slices.Delete(s.fouls, index, index+1)
	return nil
}

// SetCard assigns a team's card. A team already carrying a yellow card gets a
// red when given another yellow. A playoff card belongs to the alliance, so all
// its teams get the same one.
func (s *Session) SetCard(team int, card Card) error {
	switch card {
	case CardNone, CardYellow, CardRed, CardDQ:
	default:
		return fmt.Errorf("%w: unknown card %q", ErrInvalid, card)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkEditable(); err != nil {
		return err
	}
	alliance, ok := s.teams[team]
	if !ok {
		return fmt.Errorf("%w: team %d is not in this match", ErrInvalid, team)
	}
	if card == CardYellow && s.carried[team] {
		card = CardRed
	}
	for other, side := range s.teams {
		if other != team && !(s.rules.AllianceCards && side == alliance) {
			continue
		}
		if card == CardNone {
			delete(s.cards, strconv.Itoa(other))
		} else {
			s.cards[strconv.Itoa(other)] = card
		}
	}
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

// Unconfirm withdraws the head referee's approval so the numbers can change again.
func (s *Session) Unconfirm() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	s.confirmedBy = ""
	return nil
}

// checkEditable reports why the score cannot change, if it cannot.
func (s *Session) checkEditable() error {
	if !s.open {
		return ErrClosed
	}
	if s.confirmedBy != "" {
		return ErrConfirmed
	}
	return nil
}

// ConfirmedBy returns who approved the current numbers, if anyone.
func (s *Session) ConfirmedBy() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.confirmedBy
}

// ConnectPanel registers a scoring tablet for one alliance until DisconnectPanel.
func (s *Session) ConnectPanel(a Alliance) (*Panel, error) {
	if err := checkAlliance(a); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	panel := &Panel{alliance: a}
	s.panels[panel] = struct{}{}
	return panel, nil
}

// DisconnectPanel forgets a scoring tablet, so the match no longer waits for it.
func (s *Session) DisconnectPanel(panel *Panel) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.panels, panel)
}

// SubmitPanel records that a scoring tablet has finished with this match.
func (s *Session) SubmitPanel(panel *Panel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return ErrClosed
	}
	if _, ok := s.panels[panel]; !ok {
		return fmt.Errorf("%w: panel not connected", ErrInvalid)
	}
	panel.submitted = true
	return nil
}

// PanelSubmitted reports whether a scoring tablet has submitted this match.
func (s *Session) PanelSubmitted(panel *Panel) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return panel.submitted
}

// PanelCounts returns how many scoring tablets are connected and submitted.
func (s *Session) PanelCounts() PanelCounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.panelCounts()
}

func (s *Session) panelCounts() PanelCounts {
	var counts PanelCounts
	for panel := range s.panels {
		count := &counts.Red
		if panel.alliance == Blue {
			count = &counts.Blue
		}
		count.Connected++
		if panel.submitted {
			count.Submitted++
		}
	}
	return counts
}

func (s *Session) clearSubmissions() {
	for panel := range s.panels {
		panel.submitted = false
	}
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

// Correct applies one season command to a stored score, as a correction after
// the match does, and returns the new score with its totals. Fouls and cards are
// kept as given. No command only reads the score, for a form showing the draft.
// The match is treated as over, so a command that depends on the clock scores
// as if sent at the end.
func (r Rules) Correct(doc Document, red, blue [3]int, name string, a Alliance, args json.RawMessage) (Document, Live, error) {
	s := NewSession()
	if err := s.Restore("", red, blue, doc, nil, r, ""); err != nil {
		return Document{}, Live{}, err
	}
	if name != "" {
		if err := s.ApplySeason(name, a, args, r.Timeline.Total()); err != nil {
			return Document{}, Live{}, err
		}
	}
	corrected, err := s.Document()
	if err != nil {
		return Document{}, Live{}, err
	}
	doc.Season = corrected.Season
	// The totals are those the stored result will have once saved.
	totals, err := r.Totals(doc)
	if err != nil {
		return Document{}, Live{}, err
	}
	live := s.Live()
	live.Open = false
	live.Fouls, live.FoulList, live.Cards = doc.Fouls, doc.FoulList, doc.Cards
	live.Red, live.Blue = totals.Red, totals.Blue
	return doc, live, nil
}
