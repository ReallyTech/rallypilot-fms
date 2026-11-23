package frc2026

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// ID names this game in event settings.
const ID = "frc2026"

const (
	commandSetTower   = "set_tower"
	commandAdjustFuel = "adjust_fuel"
	commandFuelSensor = "fuel_sensor"
	// commandCountFuel is a scorer's tap on a tablet: one fuel more or less in auto
	// or teleop, filed under the shift the clock is in.
	commandCountFuel = "count_fuel"

	phaseAuto       = "auto"
	phasePause      = "pause"
	phaseTransition = "transition_shift"
	phaseEndgame    = "endgame"

	minorFoulPoints = 5
	majorFoulPoints = 15

	tieRP = 1

	// ruleG206 costs an alliance its bonus ranking points rather than giving score.
	ruleG206 = "G206"
)

// shiftPhases are the four alliance shifts on the clock.
var shiftPhases = [...]string{"shift_1", "shift_2", "shift_3", "shift_4"}

// Game is the 2026 REBUILT rules. It also implements season.RuleModule.
type Game struct{}

// Info describes the game.
func (Game) Info() season.Info {
	return season.Info{
		ID:                     ID,
		PLCPoints:              hubPoints(),
		Name:                   "2026 REBUILT",
		DefaultMinorFoulPoints: minorFoulPoints,
		DefaultMajorFoulPoints: majorFoulPoints,
		SensorCommands:         []string{commandFuelSensor},
		RankingColumns: []season.RankingColumn{
			{Key: "average_match_points", Label: messages.New("ranking.average_match_points").String(), Short: "Match"},
			{Key: "average_auto_fuel", Label: messages.New("ranking.average_auto_fuel").String(), Short: "Auto Fuel"},
			{Key: "average_tower", Label: messages.New("ranking.average_tower").String(), Short: "Tower"},
		},
	}
}

// DefaultTimeline is the clock from game manual table 6-2.
func (Game) DefaultTimeline() season.Timeline {
	timing := DefaultTiming()
	timeline := season.Timeline{
		{Name: phaseAuto, Kind: season.PhaseAuto, Duration: timing.Auto},
		{Name: phasePause, Kind: season.PhasePause, Duration: timing.Pause},
		{Name: phaseTransition, Kind: season.PhaseTeleop, Duration: timing.Transition},
	}
	for _, name := range shiftPhases {
		timeline = append(timeline, season.Phase{Name: name, Kind: season.PhaseTeleop, Duration: timing.Shift})
	}
	return append(timeline, season.Phase{Name: phaseEndgame, Kind: season.PhaseTeleop, Duration: timing.Endgame})
}

func phaseLength(timeline season.Timeline, name string) time.Duration {
	for _, phase := range timeline {
		if phase.Name == name {
			return phase.Duration
		}
	}
	return 0
}

// TimingOf reads the scoring clock back from a timeline.
func TimingOf(timeline season.Timeline) Timing {
	return Timing{
		Auto:       phaseLength(timeline, phaseAuto),
		Pause:      phaseLength(timeline, phasePause),
		Transition: phaseLength(timeline, phaseTransition),
		Shift:      phaseLength(timeline, shiftPhases[0]),
		Endgame:    phaseLength(timeline, phaseEndgame),
	}
}

// CheckTimeline requires every phase but the pause, and shifts of equal length:
// hub activity alternates by shift, so scoring cannot work otherwise.
func (Game) CheckTimeline(timeline season.Timeline) error {
	for _, name := range []string{phaseAuto, phaseTransition, shiftPhases[0], phaseEndgame} {
		if phaseLength(timeline, name) <= 0 {
			return messages.Wrap(nil, "frc2026.phase_required", "phase", name)
		}
	}
	first := phaseLength(timeline, shiftPhases[0])
	for _, name := range shiftPhases[1:] {
		if phaseLength(timeline, name) != first {
			return messages.Wrap(nil, "frc2026.shifts_equal")
		}
	}
	return nil
}

// DefaultOptions are the regional event goals from game manual table 6-5.
func (Game) DefaultOptions() json.RawMessage {
	data, err := json.Marshal(DefaultThresholds())
	if err != nil {
		panic(err) // Thresholds is plain integers.
	}
	return data
}

func decodeThresholds(options json.RawMessage) (Thresholds, error) {
	thresholds := DefaultThresholds()
	if len(options) == 0 {
		return thresholds, nil
	}
	if err := json.Unmarshal(options, &thresholds); err != nil {
		return Thresholds{}, messages.WrapCause(nil, err, "frc2026.bad_options")
	}
	return thresholds, nil
}

// CheckOptions refuses goals that cannot be reached.
func (Game) CheckOptions(options json.RawMessage) error {
	thresholds, err := decodeThresholds(options)
	if err != nil {
		return err
	}
	if thresholds.Energized < 0 || thresholds.Supercharged < 0 || thresholds.Traversal < 0 {
		return messages.Wrap(nil, "frc2026.negative_thresholds")
	}
	return nil
}

// NewScore returns a blank score.
func (Game) NewScore(options json.RawMessage) (season.Score, error) {
	thresholds, err := decodeThresholds(options)
	if err != nil {
		return nil, err
	}
	return &MatchScore{thresholds: thresholds}, nil
}

// LoadScore reads back a stored score.
func (Game) LoadScore(options, saved json.RawMessage) (season.Score, error) {
	thresholds, err := decodeThresholds(options)
	if err != nil {
		return nil, err
	}
	score := &MatchScore{thresholds: thresholds}
	if err := json.Unmarshal(saved, score); err != nil {
		return nil, fmt.Errorf("%w: REBUILT score: %v", season.ErrInvalid, err)
	}
	return score, nil
}

// RuleEffect gives the special rules their consequences.
func (Game) RuleEffect(rule string) season.RuleEffect {
	if rule == ruleG206 {
		return season.RuleEffect{NoMinorFoulPoints: true, NoBonusRP: true}
	}
	return season.RuleEffect{}
}

// MatchScore is both alliances' score in one match.
type MatchScore struct {
	Red  AllianceScore `json:"red"`
	Blue AllianceScore `json:"blue"`

	thresholds Thresholds
}

func (m *MatchScore) alliance(a season.Alliance) (*AllianceScore, error) {
	switch a {
	case season.Red:
		return &m.Red, nil
	case season.Blue:
		return &m.Blue, nil
	}
	return nil, fmt.Errorf("%w: unknown alliance %q", season.ErrInvalid, a)
}

// Apply makes one change to the score.
func (m *MatchScore) Apply(c season.Command) error {
	score, err := m.alliance(c.Alliance)
	if err != nil {
		return err
	}
	switch c.Name {
	case commandSetTower:
		var args struct {
			Endgame bool       `json:"endgame"`
			Robot   int        `json:"robot"`
			Level   TowerLevel `json:"level"`
		}
		if err := c.DecodeArgs(&args); err != nil {
			return err
		}
		switch args.Level {
		case TowerNone, TowerLevel1, TowerLevel2, TowerLevel3:
		default:
			return fmt.Errorf("%w: unknown tower level %q", season.ErrInvalid, args.Level)
		}
		if args.Robot < 0 || args.Robot >= len(score.AutoTower) {
			return fmt.Errorf("%w: robot must be 0 to 2", season.ErrInvalid)
		}
		if args.Endgame {
			score.EndgameTower[args.Robot] = args.Level
		} else {
			score.AutoTower[args.Robot] = args.Level
		}
		return nil
	case commandAdjustFuel:
		// The sensor count is left alone so later updates cannot erase a correction.
		var args struct {
			Shift Shift `json:"shift"`
			Delta int   `json:"delta"`
		}
		if err := c.DecodeArgs(&args); err != nil {
			return err
		}
		if args.Shift < 0 || args.Shift >= ShiftCount {
			return fmt.Errorf("%w: unknown shift %d", season.ErrInvalid, args.Shift)
		}
		score.FuelAdjust[args.Shift] += args.Delta
		return nil
	case commandCountFuel:
		var args struct {
			Auto  bool `json:"auto"`
			Delta int  `json:"delta"`
		}
		if err := c.DecodeArgs(&args); err != nil {
			return err
		}
		if args.Delta != 1 && args.Delta != -1 {
			return fmt.Errorf("%w: delta must be 1 or -1", season.ErrInvalid)
		}
		score.CountFuel(args.Auto, args.Delta, c.Elapsed, TimingOf(c.Timeline))
		return nil
	case commandFuelSensor:
		var args struct {
			Total int `json:"total"`
		}
		if err := c.DecodeArgs(&args); err != nil {
			return err
		}
		score.ApplySensorCount(args.Total, c.Elapsed, TimingOf(c.Timeline))
		return nil
	}
	return fmt.Errorf("%w: unknown command %q", season.ErrInvalid, c.Name)
}

// BeginTeleop fixes which alliance won auto, and so whose hub is active in which
// shift, returning the game data for robots.
func (m *MatchScore) BeginTeleop(redWinsTie bool) string {
	redWon := DecideAutoWinner(&m.Red, &m.Blue, redWinsTie)
	m.Red.WonAuto = redWon
	m.Blue.WonAuto = !redWon
	return GameData(redWon)
}

func sideResult(summary Summary) season.SideResult {
	towerPoints := summary.AutoTowerPoints + summary.TeleopTowerPoints
	return season.SideResult{
		MatchPoints:   summary.MatchPoints,
		BonusRP:       summary.BonusRP,
		RankingValues: []int{summary.MatchPoints, summary.AutoFuelPoints, towerPoints},
		Tiebreaks: []season.Tiebreak{
			{Reason: "auto_fuel", Value: summary.AutoFuelPoints},
			{Reason: "tower_points", Value: towerPoints},
		},
		Details: map[string]any{
			"autoFuelPoints":    summary.AutoFuelPoints,
			"autoTowerPoints":   summary.AutoTowerPoints,
			"teleopFuelPoints":  summary.TeleopFuelPoints,
			"teleopTowerPoints": summary.TeleopTowerPoints,
			"numFuel":           summary.NumFuel,
			"fuelGoal":          summary.FuelGoal,
			"energized":         summary.Energized,
			"supercharged":      summary.Supercharged,
			"traversal":         summary.Traversal,
		},
	}
}

// Evaluate reads the score.
func (m *MatchScore) Evaluate(red, blue season.SideInput) season.Evaluation {
	return season.Evaluation{
		Red:   sideResult(Summarize(&m.Red, m.thresholds, red)),
		Blue:  sideResult(Summarize(&m.Blue, m.thresholds, blue)),
		WinRP: WinRP(m.thresholds),
		TieRP: tieRP,
	}
}
