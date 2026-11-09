package generic

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/season"
)

func setTotal(alliance season.Alliance, args string) season.Command {
	return season.Command{Name: commandSetTotal, Alliance: alliance, Args: json.RawMessage(args)}
}

func TestTotals(t *testing.T) {
	game := Game{}
	score, err := game.NewScore(game.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, good := range []season.Command{setTotal(season.Red, `{"total":12}`), setTotal(season.Blue, `{"total":8}`)} {
		if err := score.Apply(good); err != nil {
			t.Fatal(err)
		}
	}
	evaluation := score.Evaluate(season.SideInput{}, season.SideInput{Disqualified: true})
	if evaluation.Red.MatchPoints != 12 || evaluation.Blue.MatchPoints != 0 || evaluation.WinRP != 3 || evaluation.TieRP != 1 {
		t.Fatalf("%+v", evaluation)
	}
	if evaluation.Red.RankingValues[0] != 12 || len(evaluation.Red.Tiebreaks) != 0 {
		t.Fatalf("%+v", evaluation.Red)
	}
	if data := score.BeginTeleop(true); data != "" {
		t.Errorf("game data = %q", data)
	}
	for _, bad := range []season.Command{
		setTotal(season.Red, `{"total":-1}`),
		setTotal("green", `{"total":1}`),
		setTotal(season.Red, `nope`),
		{Name: commandSetTotal, Alliance: season.Red},
		{Name: "other", Alliance: season.Red},
	} {
		if err := score.Apply(bad); !errors.Is(err, season.ErrInvalid) {
			t.Errorf("%s %s: %v", bad.Name, bad.Args, err)
		}
	}

	data, err := json.Marshal(score)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := game.LoadScore(nil, data)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Evaluate(season.SideInput{}, season.SideInput{}); got.Blue.MatchPoints != 8 {
		t.Errorf("after reload = %+v", got)
	}
	if _, err := game.LoadScore(nil, json.RawMessage(`[]`)); !errors.Is(err, season.ErrInvalid) {
		t.Errorf("bad stored score: %v", err)
	}
	breakdown := score.Breakdown(season.Red, season.Totals{MatchPoints: 12, FoulPoints: 5, Score: 17, RankingPoints: 3}, true)
	if breakdown["totalPoints"] != 17 || breakdown["rp"] != 3 {
		t.Errorf("breakdown = %v", breakdown)
	}
	if _, ok := score.Breakdown(season.Red, season.Totals{}, false)["rp"]; ok {
		t.Error("unexpected rp")
	}
}

func TestClock(t *testing.T) {
	game := Game{}
	timeline := game.DefaultTimeline()
	if err := game.CheckTimeline(timeline); err != nil {
		t.Fatal(err)
	}
	if err := game.CheckOptions(game.DefaultOptions()); err != nil {
		t.Fatal(err)
	}
	// Any part can go, so long as something remains.
	teleopOnly := timeline.WithSeconds(map[string]int{"auto": 0, "pause": 0, "endgame": 0, "teleop": 90})
	if err := game.CheckTimeline(teleopOnly); err != nil {
		t.Error(err)
	}
	if got := teleopOnly.Total(); got != 90*time.Second || len(teleopOnly) != 1 {
		t.Errorf("clock = %+v", teleopOnly)
	}
	nothing := timeline.WithSeconds(map[string]int{"auto": 0, "pause": 0, "teleop": 0, "endgame": 0})
	if game.CheckTimeline(nothing) == nil {
		t.Error("accepted a match with no clock")
	}
}
