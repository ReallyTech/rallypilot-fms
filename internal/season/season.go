// Package season defines what changes from one game to the next. The event flow,
// fouls, cards, rankings and playoffs are the same for every game, and a Game
// supplies only the rest: the clock, the score and what the score is worth.
package season

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrInvalid marks a score command with bad input.
var ErrInvalid = errors.New("invalid score command")

// PhaseKind is how robots behave during a phase.
type PhaseKind string

const (
	PhaseAuto   PhaseKind = "auto"
	PhasePause  PhaseKind = "pause"
	PhaseTeleop PhaseKind = "teleop"
)

// Phase is one segment of the match clock.
type Phase struct {
	Name     string
	Kind     PhaseKind
	Duration time.Duration
}

// Timeline is the ordered phases of a match.
type Timeline []Phase

// Total returns the full length of the match.
func (t Timeline) Total() time.Duration {
	var total time.Duration
	for _, phase := range t {
		total += phase.Duration
	}
	return total
}

// KindDuration returns the combined length of all phases of one kind.
func (t Timeline) KindDuration(kind PhaseKind) time.Duration {
	var total time.Duration
	for _, phase := range t {
		if phase.Kind == kind {
			total += phase.Duration
		}
	}
	return total
}

// WithSeconds returns a copy using the event's phase lengths. Phases not named
// keep their length, and a phase set to zero is left out of the match.
func (t Timeline) WithSeconds(seconds map[string]int) Timeline {
	adjusted := make(Timeline, 0, len(t))
	for _, phase := range t {
		if length, ok := seconds[phase.Name]; ok {
			phase.Duration = time.Duration(length) * time.Second
		}
		if phase.Duration > 0 {
			adjusted = append(adjusted, phase)
		}
	}
	return adjusted
}

// Alliance names one side of the field.
type Alliance string

const (
	Red  Alliance = "red"
	Blue Alliance = "blue"
)

// Valid reports whether a is a real alliance.
func (a Alliance) Valid() bool {
	return a == Red || a == Blue
}

// RankingColumn names one value teams are sorted by after ranking score. The key
// is what uploads call it.
type RankingColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Short is a brief English name for audience-facing tables and The Blue
	// Alliance, such as "Auto Fuel".
	Short string `json:"short"`
}

// Info describes a game to the rest of the system.
type Info struct {
	PLCPoints PLCPoints `json:"plcPoints"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	// DefaultMinorFoulPoints and DefaultMajorFoulPoints seed the event settings.
	DefaultMinorFoulPoints int `json:"defaultMinorFoulPoints"`
	DefaultMajorFoulPoints int `json:"defaultMajorFoulPoints"`
	// SensorCommands come from field hardware: only field staff may send them, and
	// they never clear the head referee's confirmation.
	SensorCommands []string `json:"sensorCommands"`
	// RankingColumns follow ranking score in the sort order, in priority order.
	RankingColumns []RankingColumn `json:"rankingColumns"`
}

// Command is one season-specific change to the score.
type Command struct {
	Name     string
	Alliance Alliance
	Args     json.RawMessage
	// Elapsed is the time since the match started.
	Elapsed time.Duration
	// Timeline is the clock this match runs on.
	Timeline Timeline
}

// DecodeArgs reads a command's arguments, refusing anything malformed.
func (c Command) DecodeArgs(target any) error {
	if len(c.Args) == 0 {
		return fmt.Errorf("%w: %s needs arguments", ErrInvalid, c.Name)
	}
	if err := json.Unmarshal(c.Args, target); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrInvalid, c.Name, err)
	}
	return nil
}

// SideInput is what the core knows about an alliance that changes its score.
type SideInput struct {
	// Disqualified zeroes the alliance, as a playoff red card does.
	Disqualified bool
	// NoBonusRP removes the alliance's bonus ranking points.
	NoBonusRP bool
}

// Tiebreak is one value compared when a playoff match ends level on score.
type Tiebreak struct {
	Reason string `json:"reason"`
	Value  int    `json:"value"`
}

// SideResult is what a game makes of one alliance's score, before fouls.
type SideResult struct {
	MatchPoints int `json:"matchPoints"`
	BonusRP     int `json:"bonusRP"`
	// RankingValues line up with Info.RankingColumns.
	RankingValues []int `json:"rankingValues"`
	// Tiebreaks are in priority order and always list the same reasons.
	Tiebreaks []Tiebreak `json:"tiebreaks"`
	// Details holds whatever the game's own screens need.
	Details map[string]any `json:"details"`
}

// Evaluation is a game's reading of a whole match.
type Evaluation struct {
	Red, Blue SideResult
	WinRP     int
	TieRP     int
}

// Totals is an alliance's final numbers, for the upload format.
type Totals struct {
	MatchPoints   int
	FoulPoints    int
	Score         int
	RankingPoints int
	MinorFouls    int
	MajorFouls    int
	NoBonusRP     bool
	Disqualified  bool
}

// Score is the season-specific part of a match score. Implementations marshal to
// JSON for storage and for the game's screens.
type Score interface {
	// Apply makes one change, returning an error wrapping ErrInvalid for bad input.
	Apply(Command) error
	// BeginTeleop runs when teleop starts and returns the message for robots, or
	// nothing. A game that picks at random on a tie uses redWinsTie.
	BeginTeleop(redWinsTie bool) string
	// Evaluate reads the score.
	Evaluate(red, blue SideInput) Evaluation
	// Breakdown returns one alliance in the Scoreboard upload format.
	Breakdown(alliance Alliance, totals Totals, includeRP bool) map[string]any
}

// Game is one season's rules.
type Game interface {
	Info() Info
	// DefaultTimeline is the clock before an event changes any phase length.
	DefaultTimeline() Timeline
	// CheckTimeline refuses a clock this game cannot be scored on.
	CheckTimeline(Timeline) error
	// DefaultOptions are the game's own settings for a new event.
	DefaultOptions() json.RawMessage
	// CheckOptions refuses settings this game cannot use.
	CheckOptions(json.RawMessage) error
	// NewScore returns a blank score.
	NewScore(options json.RawMessage) (Score, error)
	// LoadScore reads back a stored score.
	LoadScore(options, saved json.RawMessage) (Score, error)
}

// RuleEffect is what calling a rule does beyond being on the record.
type RuleEffect struct {
	// NoMinorFoulPoints means a minor call of this rule gives no foul credit.
	NoMinorFoulPoints bool
	// NoBonusRP costs the penalized alliance its bonus ranking points.
	NoBonusRP bool
}

// RuleSeverity is whether calling a rule makes a minor foul, a major one, or
// either at the referee's word.
type RuleSeverity string

const (
	RuleMinor  RuleSeverity = "minor"
	RuleMajor  RuleSeverity = "major"
	RuleEither RuleSeverity = "either"
)

// Rule is one rule a referee can call, as the referee tablets list it.
type Rule struct {
	Number   string       `json:"number"`
	Severity RuleSeverity `json:"severity"`
	// Summary is a short description in Chinese for the referee to pick by.
	Summary string `json:"summary"`
}

// RuleModule is the optional detail layer on fouls. Without it, the core only
// counts minor and major fouls. A Game offers it by also implementing this.
type RuleModule interface {
	RuleEffect(rule string) RuleEffect
	// Rules lists the rules a referee picks a foul's rule from.
	Rules() []Rule
}

// PLCPoint is one named season point on the field PLC.
type PLCPoint struct {
	Name           string `json:"name"`
	Label          string `json:"label"`
	DefaultAddress int    `json:"defaultAddress"`
}

// PLCPoints declares holding registers and output coils.
type PLCPoints struct {
	Counters []PLCPoint `json:"counters"`
	Outputs  []PLCPoint `json:"outputs"`
}

// FieldMoment describes the match for powered field elements.
type FieldMoment struct {
	Running    bool
	Ended      bool
	Aborted    bool
	Elapsed    time.Duration
	StoppedAt  time.Duration
	Timeline   Timeline
	FieldEStop bool
	BlinkOn    bool
}

// FieldElements is optionally implemented by scores with powered field elements.
type FieldElements interface {
	CounterCommands(map[string]int) []CounterCommand
	FieldOutputs(FieldMoment) map[string]bool
}

// CounterCommand is a season command produced by hardware counts.
type CounterCommand struct {
	Command  string
	Alliance Alliance
	Args     json.RawMessage
}
