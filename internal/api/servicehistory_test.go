package api

import (
	"testing"
	"time"
)

// TestServiceHistory checks that only real changes are kept, newest first.
func TestServiceHistory(t *testing.T) {
	var history serviceHistory
	start := time.Unix(1000, 0)
	plc := func(level, state string) []serviceStatus {
		return []serviceStatus{{ID: "plc", Level: level, State: state}, {ID: "tba", Level: levelOff, State: "off"}}
	}
	if changes := history.observe(start, plc(levelOK, "ok")); len(changes) != 0 {
		t.Fatalf("first reading of working services recorded: %+v", changes)
	}
	history.observe(start.Add(time.Second), plc(levelOK, "ok"))
	history.observe(start.Add(2*time.Second), plc(levelBad, "disconnected"))
	changes := history.observe(start.Add(3*time.Second), plc(levelOK, "ok"))
	if len(changes) != 2 || changes[0].State != "ok" || changes[1].State != "disconnected" ||
		changes[1].AtMs != start.Add(2*time.Second).UnixMilli() {
		t.Fatalf("changes = %+v", changes)
	}
	for index := range serviceHistoryLimit {
		state := "ok"
		if index%2 == 0 {
			state = "disconnected"
		}
		history.observe(start.Add(time.Duration(10+index)*time.Second), plc(levelBad, state))
	}
	if changes := history.observe(start.Add(time.Hour), plc(levelBad, "ok")); len(changes) != serviceHistoryLimit {
		t.Fatalf("kept %d changes", len(changes))
	}
}
