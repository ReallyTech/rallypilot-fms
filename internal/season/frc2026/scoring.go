// Package frc2026 implements REBUILT scoring independently of field hardware.
package frc2026

import "time"

const (
	autoTowerPointsPerRobot = 15
	maxAutoTowerRobots      = 2
	majorFoulPoints         = 15
	minorFoulPoints         = 5
	ruleG206                = "G206"
)

// TowerLevel is how high a robot finished on the tower.
type TowerLevel string

const (
	TowerNone   TowerLevel = "None"
	TowerLevel1 TowerLevel = "Level1"
	TowerLevel2 TowerLevel = "Level2"
	TowerLevel3 TowerLevel = "Level3"
)

// Shift is a period during which fuel is counted separately.
type Shift int

const (
	ShiftAuto Shift = iota
	ShiftTransition
	Shift1
	Shift2
	Shift3
	Shift4
	ShiftEndgame
	ShiftPostMatch
	ShiftCount
)

// Foul is a foul committed by an alliance.
type Foul struct {
	Major bool   `json:"major"`
	Team  int    `json:"team"`
	Rule  string `json:"rule"`
}

// Points returns what the foul gives the opposing alliance.
func (f Foul) Points() int {
	if f.Major {
		return majorFoulPoints
	}
	if f.Rule == ruleG206 {
		return 0 // G206 costs bonus ranking points rather than score.
	}
	return minorFoulPoints
}

// Thresholds are the goals for bonus ranking points.
type Thresholds struct {
	Energized    int `json:"energized"`
	Supercharged int `json:"supercharged"`
	Traversal    int `json:"traversal"`
}

func DefaultThresholds() Thresholds { return Thresholds{100, 360, 50} }

// Timing is the length of each part of the match clock.
type Timing struct{ Auto, Pause, Transition, Shift, Endgame time.Duration }

func DefaultTiming() Timing {
	return Timing{20 * time.Second, 3 * time.Second, 10 * time.Second, 25 * time.Second, 30 * time.Second}
}

const ScoringGrace = 3 * time.Second

// AllianceScore is everything recorded about one alliance in a match.
type AllianceScore struct {
	AutoTower    [3]TowerLevel   `json:"autoTower"`
	EndgameTower [3]TowerLevel   `json:"endgameTower"`
	FuelSensor   [ShiftCount]int `json:"fuelSensor"`
	FuelAdjust   [ShiftCount]int `json:"fuelAdjust"`
	WonAuto      bool            `json:"wonAuto"`
	Fouls        []Foul          `json:"fouls"`
	PlayoffDQ    bool            `json:"playoffDQ"`
}

// FuelCount is the fuel in a shift after manual corrections, never below zero.
func (a *AllianceScore) FuelCount(shift Shift) int {
	return max(a.FuelSensor[shift]+a.FuelAdjust[shift], 0)
}

// ShiftActive reports whether the alliance's hub scores during a shift.
func (a *AllianceScore) ShiftActive(shift Shift) bool {
	switch shift {
	case ShiftAuto, ShiftTransition, ShiftEndgame, ShiftPostMatch:
		return true
	case Shift1, Shift3:
		return !a.WonAuto
	case Shift2, Shift4:
		return a.WonAuto
	}
	return false
}

// ActiveFuel is the fuel that scores in a shift.
func (a *AllianceScore) ActiveFuel(shift Shift) int {
	if a.ShiftActive(shift) {
		return a.FuelCount(shift)
	}
	return 0
}

func (a *AllianceScore) TeleopActiveFuel() int {
	total := 0
	for shift := ShiftTransition; shift < ShiftCount; shift++ {
		total += a.ActiveFuel(shift)
	}
	return total
}

// ShiftAt returns the shift that fuel scored at elapsed belongs to. Fuel still in
// flight when a shift ends counts for it, but only if that hub was active.
func (a *AllianceScore) ShiftAt(elapsed time.Duration, t Timing) (Shift, bool) {
	if elapsed < 0 {
		return 0, false
	}
	shiftEnd := t.Auto
	for shift := ShiftAuto; shift <= Shift4; shift++ {
		if shift == ShiftTransition {
			shiftEnd += t.Pause + t.Transition
		} else if shift >= Shift1 {
			shiftEnd += t.Shift
		}
		grace := time.Duration(0)
		if a.ShiftActive(shift) {
			grace = ScoringGrace
		}
		if elapsed < shiftEnd+grace {
			return shift, true
		}
	}
	matchEnd := shiftEnd + t.Endgame
	if elapsed < matchEnd {
		return ShiftEndgame, true
	}
	if elapsed < matchEnd+ScoringGrace {
		return ShiftPostMatch, true
	}
	return 0, false
}

// ApplySensorCount credits new fuel from the hardware's cumulative count to the
// shift it arrived in.
func (a *AllianceScore) ApplySensorCount(total int, elapsed time.Duration, t Timing) {
	newFuel := total
	for _, counted := range a.FuelSensor {
		newFuel -= counted
	}
	if newFuel <= 0 {
		return
	}
	if shift, ok := a.ShiftAt(elapsed, t); ok {
		a.FuelSensor[shift] += newFuel
	}
}

// DecideAutoWinner reports whether red won auto. The caller supplies redWinsTie,
// so this package stays free of randomness.
func DecideAutoWinner(red, blue *AllianceScore, redWinsTie bool) bool {
	redFuel, blueFuel := red.ActiveFuel(ShiftAuto), blue.ActiveFuel(ShiftAuto)
	if redFuel == blueFuel {
		return redWinsTie
	}
	return redFuel > blueFuel
}

// GameData is the message telling robots who won auto.
func GameData(redWonAuto bool) string {
	if redWonAuto {
		return "R"
	}
	return "B"
}

// Summary is the totals derived from an AllianceScore.
type Summary struct {
	AutoFuelPoints     int  `json:"autoFuelPoints"`
	AutoTowerPoints    int  `json:"autoTowerPoints"`
	TeleopFuelPoints   int  `json:"teleopFuelPoints"`
	TeleopTowerPoints  int  `json:"teleopTowerPoints"`
	NumFuel            int  `json:"numFuel"`
	FuelGoal           int  `json:"fuelGoal"`
	MatchPoints        int  `json:"matchPoints"`
	FoulPoints         int  `json:"foulPoints"`
	Score              int  `json:"score"`
	BonusRP            int  `json:"bonusRP"`
	OpponentMajorFouls int  `json:"opponentMajorFouls"`
	PlayoffDQ          bool `json:"playoffDQ"`
	Energized          bool `json:"energized"`
	Supercharged       bool `json:"supercharged"`
	Traversal          bool `json:"traversal"`
}

// Summarize totals one alliance's score. Foul points come from the opponent's fouls.
func Summarize(own, opponent *AllianceScore, th Thresholds) Summary {
	if own.PlayoffDQ {
		return Summary{PlayoffDQ: true}
	}
	summary := Summary{
		AutoFuelPoints:   own.ActiveFuel(ShiftAuto),
		TeleopFuelPoints: own.TeleopActiveFuel(),
		FuelGoal:         th.Energized,
	}
	for _, level := range own.AutoTower {
		switch level {
		case TowerLevel1, TowerLevel2, TowerLevel3:
			summary.AutoTowerPoints += autoTowerPointsPerRobot
		}
	}
	summary.AutoTowerPoints = min(summary.AutoTowerPoints, maxAutoTowerRobots*autoTowerPointsPerRobot)
	for _, level := range own.EndgameTower {
		switch level {
		case TowerLevel1:
			summary.TeleopTowerPoints += 10
		case TowerLevel2:
			summary.TeleopTowerPoints += 20
		case TowerLevel3:
			summary.TeleopTowerPoints += 30
		}
	}
	summary.NumFuel = summary.AutoFuelPoints + summary.TeleopFuelPoints
	summary.MatchPoints = summary.NumFuel + summary.AutoTowerPoints + summary.TeleopTowerPoints
	for _, foul := range opponent.Fouls {
		summary.FoulPoints += foul.Points()
		if foul.Major {
			summary.OpponentMajorFouls++
		}
	}
	summary.Score = summary.MatchPoints + summary.FoulPoints
	summary.Energized = summary.NumFuel >= th.Energized
	summary.Supercharged = summary.NumFuel >= th.Supercharged
	if summary.Energized {
		summary.FuelGoal = th.Supercharged
	}
	summary.Traversal = th.Traversal != 0 && summary.AutoTowerPoints+summary.TeleopTowerPoints >= th.Traversal
	for _, foul := range own.Fouls {
		if foul.Rule == ruleG206 {
			summary.Energized = false
			summary.Supercharged = false
			summary.Traversal = false
		}
	}
	for _, achieved := range []bool{summary.Energized, summary.Supercharged, summary.Traversal} {
		if achieved {
			summary.BonusRP++
		}
	}
	return summary
}

// Winner names the side that won a match, or a tie.
type Winner string

const (
	WinnerRed  Winner = "red"
	WinnerBlue Winner = "blue"
	WinnerTie  Winner = "tie"
)

// DetermineWinner decides a match. Playoffs break score ties, in the order listed,
// and name the reason.
func DetermineWinner(red, blue Summary, playoffTiebreak bool) (Winner, string) {
	if red.PlayoffDQ != blue.PlayoffDQ {
		if red.PlayoffDQ {
			return WinnerBlue, ""
		}
		return WinnerRed, ""
	}
	type criterion struct {
		redValue, blueValue int
		reason              string
	}
	criteria := []criterion{{red.Score, blue.Score, ""}}
	if playoffTiebreak {
		criteria = append(criteria,
			criterion{red.OpponentMajorFouls, blue.OpponentMajorFouls, "major_fouls"},
			criterion{red.AutoFuelPoints, blue.AutoFuelPoints, "auto_fuel"},
			criterion{red.AutoTowerPoints + red.TeleopTowerPoints, blue.AutoTowerPoints + blue.TeleopTowerPoints, "tower_points"},
		)
	}
	for _, c := range criteria {
		if c.redValue > c.blueValue {
			return WinnerRed, c.reason
		}
		if c.redValue < c.blueValue {
			return WinnerBlue, c.reason
		}
	}
	if playoffTiebreak {
		return WinnerTie, "true_tie"
	}
	return WinnerTie, ""
}

// WinRP is the ranking points for a win. With the tower bonus disabled, a win is
// worth one less so the total available stays consistent.
func WinRP(th Thresholds) int {
	if th.Traversal == 0 {
		return 2
	}
	return 3
}

// MatchRP is the ranking points an alliance earned in a match.
func MatchRP(own, opp Summary, th Thresholds) int {
	points := own.BonusRP
	if own.Score > opp.Score {
		points += WinRP(th)
	} else if own.Score == opp.Score {
		points++
	}
	return points
}
