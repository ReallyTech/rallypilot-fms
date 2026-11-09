package frc2026

import (
	"strconv"

	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// Breakdown returns one alliance's score in the upload format. Its field names are
// defined by the Scoreboard season definition in testdata.
func (m *MatchScore) Breakdown(alliance season.Alliance, totals season.Totals, includeRP bool) map[string]any {
	own := &m.Red
	if alliance == season.Blue {
		own = &m.Blue
	}
	summary := Summarize(own, m.thresholds, season.SideInput{Disqualified: totals.Disqualified, NoBonusRP: totals.NoBonusRP})
	hub := make(map[string]any)
	for shift, name := range []string{"auto", "transition", "shift1", "shift2", "shift3", "shift4", "endgame"} {
		fuel := own.ActiveFuel(Shift(shift))
		if Shift(shift) == ShiftEndgame {
			fuel += own.ActiveFuel(ShiftPostMatch)
		}
		hub[name+"Count"] = fuel
		hub[name+"Points"] = fuel
	}
	teleopFuel := own.TeleopActiveFuel()
	totalFuel := own.ActiveFuel(ShiftAuto) + teleopFuel
	hub["teleopCount"] = teleopFuel
	hub["teleopPoints"] = teleopFuel
	hub["totalCount"] = totalFuel
	hub["totalPoints"] = totalFuel

	breakdown := map[string]any{
		"hubScore":             hub,
		"autoTowerPoints":      summary.AutoTowerPoints,
		"endGameTowerPoints":   summary.TeleopTowerPoints,
		"totalTowerPoints":     summary.AutoTowerPoints + summary.TeleopTowerPoints,
		"totalAutoPoints":      summary.AutoFuelPoints + summary.AutoTowerPoints,
		"totalTeleopPoints":    summary.TeleopFuelPoints + summary.TeleopTowerPoints,
		"energizedAchieved":    summary.Energized,
		"superchargedAchieved": summary.Supercharged,
		"traversalAchieved":    summary.Traversal,
		"minorFoulCount":       totals.MinorFouls,
		"majorFoulCount":       totals.MajorFouls,
		"g206Penalty":          totals.NoBonusRP,
		"adjustPoints":         0,
		"foulPoints":           totals.FoulPoints,
		"totalPoints":          totals.Score,
	}
	for robot := range own.AutoTower {
		number := strconv.Itoa(robot + 1)
		breakdown["autoTowerRobot"+number] = towerName(own.AutoTower[robot])
		breakdown["endGameTowerRobot"+number] = towerName(own.EndgameTower[robot])
	}
	if includeRP {
		breakdown["rp"] = totals.RankingPoints
	}
	return breakdown
}

func towerName(level TowerLevel) string {
	if level == "" {
		return string(TowerNone)
	}
	return string(level)
}
