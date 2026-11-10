package fielddevices

import (
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
)

func TestSeasonPointAddresses(t *testing.T) {
	points := frc2026.Game{}.Info().PLCPoints
	counters := namedPoints(points.Counters, nil)
	outputs := namedPoints(points.Outputs, map[string]int{"red_hub_motor": 30})
	if counters[0].Address != 0 || counters[1].Address != 1 || outputs[0].Address != 30 || outputs[1].Address != 17 {
		t.Fatal(counters, outputs)
	}
}
