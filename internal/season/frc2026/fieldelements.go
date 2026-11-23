package frc2026

import (
	"encoding/json"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// Hub timing beyond the match clock.
const (
	// motorRunOnAfterMatch keeps the hub motors turning after the scoring grace so
	// the last balls clear.
	motorRunOnAfterMatch = 2 * time.Second
	// hubWarning is how long before a hub goes inactive its light blinks.
	hubWarning = 3 * time.Second
)

// hubPoints are the 2026 field PLC points; addresses are defaults the FTA can change.
func hubPoints() season.PLCPoints {
	return season.PLCPoints{
		Counters: []season.PLCPoint{
			{Name: "red_hub_count", Label: messages.New("frc2026.field.red_hub_count").String(), DefaultAddress: 0},
			{Name: "blue_hub_count", Label: messages.New("frc2026.field.blue_hub_count").String(), DefaultAddress: 1},
		},
		Outputs: []season.PLCPoint{
			{Name: "red_hub_motor", Label: messages.New("frc2026.field.red_hub_motor").String(), DefaultAddress: 16},
			{Name: "blue_hub_motor", Label: messages.New("frc2026.field.blue_hub_motor").String(), DefaultAddress: 17},
			{Name: "red_hub_light", Label: messages.New("frc2026.field.red_hub_light").String(), DefaultAddress: 18},
			{Name: "blue_hub_light", Label: messages.New("frc2026.field.blue_hub_light").String(), DefaultAddress: 19},
		},
	}
}

// CounterCommands translates cumulative hub counts into sensor commands.
func (m *MatchScore) CounterCommands(counters map[string]int) []season.CounterCommand {
	var commands []season.CounterCommand
	for _, alliance := range []season.Alliance{season.Red, season.Blue} {
		if total, ok := counters[string(alliance)+"_hub_count"]; ok {
			args, _ := json.Marshal(struct {
				Total int `json:"total"`
			}{total})
			commands = append(commands, season.CounterCommand{Command: commandFuelSensor, Alliance: alliance, Args: args})
		}
	}
	return commands
}

// FieldOutputs drives motors and hub activity warning lights.
func (m *MatchScore) FieldOutputs(moment season.FieldMoment) map[string]bool {
	outputs := make(map[string]bool, 4)
	stop := moment.Timeline.Total()
	if moment.Aborted {
		stop = moment.StoppedAt
	}
	motor := !moment.FieldEStop && (moment.Running || moment.Ended && moment.Elapsed < stop+ScoringGrace+motorRunOnAfterMatch)
	for _, alliance := range []season.Alliance{season.Red, season.Blue} {
		score, _ := m.alliance(alliance)
		light := false
		if moment.Running && moment.Elapsed >= 0 {
			end := time.Duration(0)
			for _, phase := range moment.Timeline {
				end += phase.Duration
				if moment.Elapsed >= end {
					continue
				}
				switch phase.Name {
				case phaseAuto, phasePause:
					light = true
				case phaseTransition:
					light = !score.WonAuto || moment.BlinkOn
				default:
					shift, ok := score.shiftAt(moment.Elapsed, TimingOf(moment.Timeline), false)
					light = ok && score.ShiftActive(shift)
					if light && end-moment.Elapsed <= hubWarning {
						light = moment.BlinkOn
					}
				}
				break
			}
		}
		outputs[string(alliance)+"_hub_motor"] = motor
		outputs[string(alliance)+"_hub_light"] = light
	}
	return outputs
}
