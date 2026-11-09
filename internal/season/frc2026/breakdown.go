package frc2026

import "strconv"

// Breakdown returns one alliance's score in the upload format. Its field names are
// defined by the Scoreboard season definition in testdata.
func Breakdown(own, opponent *AllianceScore, th Thresholds, includeRP bool) map[string]any {
	summary := Summarize(own, opponent, th)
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

	minorFouls, majorFouls := 0, 0
	g206Penalty := false
	for _, foul := range own.Fouls {
		if foul.Major {
			majorFouls++
		} else if foul.Points() > 0 {
			minorFouls++
		}
		if foul.Rule == ruleG206 {
			g206Penalty = true
		}
	}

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
		"minorFoulCount":       minorFouls,
		"majorFoulCount":       majorFouls,
		"g206Penalty":          g206Penalty,
		"adjustPoints":         0,
		"foulPoints":           summary.FoulPoints,
		"totalPoints":          summary.Score,
	}
	for robot := range own.AutoTower {
		number := strconv.Itoa(robot + 1)
		breakdown["autoTowerRobot"+number] = towerName(own.AutoTower[robot])
		breakdown["endGameTowerRobot"+number] = towerName(own.EndgameTower[robot])
	}
	if includeRP {
		breakdown["rp"] = MatchRP(summary, Summarize(opponent, own, th), th)
	}
	return breakdown
}

func towerName(level TowerLevel) string {
	if level == "" {
		return string(TowerNone)
	}
	return string(level)
}
