package frc2026

import (
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/season"
)

func TestHubOutputs(t *testing.T) {
	for _, shortened := range []bool{false, true} {
		timeline := Game{}.DefaultTimeline()
		if shortened {
			for index := range timeline {
				timeline[index].Duration /= 2
			}
		}
		for _, redWon := range []bool{false, true} {
			score := &MatchScore{Red: AllianceScore{WonAuto: redWon}, Blue: AllianceScore{WonAuto: !redWon}}
			if outputs := score.FieldOutputs(season.FieldMoment{Running: true, Timeline: timeline, FieldEStop: true}); outputs["red_hub_motor"] || outputs["blue_hub_motor"] {
				t.Fatal("E-stop left motors on")
			}
			end := time.Duration(0)
			for index, phase := range timeline {
				for _, blink := range []bool{false, true} {
					for _, warning := range []bool{false, true} {
						elapsed := end + phase.Duration/2
						if warning {
							elapsed = end + phase.Duration - time.Millisecond
						}
						outputs := score.FieldOutputs(season.FieldMoment{Running: true, Elapsed: elapsed, Timeline: timeline, BlinkOn: blink})
						for _, alliance := range []season.Alliance{season.Red, season.Blue} {
							own, _ := score.alliance(alliance)
							expected := true
							if index == 2 {
								expected = !own.WonAuto || blink
							}
							if index > 2 {
								shift := Shift(int(Shift1) + index - 3)
								expected = own.ShiftActive(shift)
								if expected && end+phase.Duration-elapsed <= hubWarning {
									expected = blink
								}
							}
							if outputs[string(alliance)+"_hub_light"] != expected || !outputs[string(alliance)+"_hub_motor"] {
								t.Fatalf("short=%v winner=%v phase=%s warning=%v blink=%v: %v", shortened, redWon, phase.Name, warning, blink, outputs)
							}
						}
					}
				}
				end += phase.Duration
			}
			for _, aborted := range []bool{false, true} {
				stop := timeline.Total()
				if aborted {
					stop = time.Second
				}
				for _, offset := range []time.Duration{0, ScoringGrace + motorRunOnAfterMatch - time.Millisecond, ScoringGrace + motorRunOnAfterMatch} {
					for _, estop := range []bool{false, true} {
						outputs := score.FieldOutputs(season.FieldMoment{Ended: true, Aborted: aborted, StoppedAt: stop, Elapsed: stop + offset, Timeline: timeline, FieldEStop: estop})
						expected := !estop && offset < ScoringGrace+motorRunOnAfterMatch
						if outputs["red_hub_motor"] != expected || outputs["blue_hub_motor"] != expected || outputs["red_hub_light"] || outputs["blue_hub_light"] {
							t.Fatal(outputs)
						}
					}
				}
			}
			if outputs := score.FieldOutputs(season.FieldMoment{Timeline: timeline}); outputs["red_hub_motor"] || outputs["red_hub_light"] {
				t.Fatal(outputs)
			}
		}
	}
}
func TestHubCounters(t *testing.T) {
	score := &MatchScore{}
	if commands := score.CounterCommands(nil); len(commands) != 0 {
		t.Fatal(commands)
	}
	commands := score.CounterCommands(map[string]int{"red_hub_count": 12, "blue_hub_count": 7})
	if len(commands) != 2 || commands[0].Command != commandFuelSensor || string(commands[0].Args) != `{"total":12}` || commands[0].Alliance != season.Red {
		t.Fatal(commands)
	}
}
