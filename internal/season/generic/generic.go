// Package generic is a game that only records each alliance's total. How the total
// is worked out is left to the organizer, so any robot contest can use it.
package generic

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// ID names this game in event settings.
const ID = "generic"

const (
	commandSetTotal = "set_total"

	winRP = 3
	tieRP = 1

	defaultFoulPoints      = 5
	defaultMajorFoulPoints = 15
)

// Game records totals only.
type Game struct{}

// Info describes the game.
func (Game) Info() season.Info {
	return season.Info{
		ID:                     ID,
		Name:                   messages.New("generic.name").String(),
		DefaultMinorFoulPoints: defaultFoulPoints,
		DefaultMajorFoulPoints: defaultMajorFoulPoints,
		SensorCommands:         []string{},
		RankingColumns:         []season.RankingColumn{{Key: "average_match_points", Label: messages.New("ranking.average_match_points").String(), Short: "Match"}},
	}
}

// DefaultTimeline is a common match shape. Any phase can be changed or removed.
func (Game) DefaultTimeline() season.Timeline {
	return season.Timeline{
		{Name: "auto", Kind: season.PhaseAuto, Duration: 15 * time.Second},
		{Name: "pause", Kind: season.PhasePause, Duration: 3 * time.Second},
		{Name: "teleop", Kind: season.PhaseTeleop, Duration: 105 * time.Second},
		{Name: "endgame", Kind: season.PhaseTeleop, Duration: 30 * time.Second},
	}
}

// CheckTimeline only needs some part of the match to remain.
func (Game) CheckTimeline(timeline season.Timeline) error {
	if timeline.Total() <= 0 {
		return messages.Wrap(nil, "generic.phase_required")
	}
	return nil
}

// DefaultOptions is empty: the game has no settings of its own.
func (Game) DefaultOptions() json.RawMessage { return json.RawMessage(`{}`) }

// CheckOptions accepts anything, since nothing is read.
func (Game) CheckOptions(json.RawMessage) error { return nil }

// NewScore returns a blank score.
func (Game) NewScore(json.RawMessage) (season.Score, error) { return &MatchScore{}, nil }

// LoadScore reads back a stored score.
func (Game) LoadScore(_, saved json.RawMessage) (season.Score, error) {
	score := &MatchScore{}
	if err := json.Unmarshal(saved, score); err != nil {
		return nil, fmt.Errorf("%w: generic score: %v", season.ErrInvalid, err)
	}
	return score, nil
}

// MatchScore is each alliance's total, before fouls.
type MatchScore struct {
	Red  int `json:"red"`
	Blue int `json:"blue"`
}

// Apply records a total.
func (m *MatchScore) Apply(c season.Command) error {
	if c.Name != commandSetTotal {
		return fmt.Errorf("%w: unknown command %q", season.ErrInvalid, c.Name)
	}
	var args struct {
		Total int `json:"total"`
	}
	if err := c.DecodeArgs(&args); err != nil {
		return err
	}
	if args.Total < 0 {
		return fmt.Errorf("%w: total must not be negative", season.ErrInvalid)
	}
	switch c.Alliance {
	case season.Red:
		m.Red = args.Total
	case season.Blue:
		m.Blue = args.Total
	default:
		return fmt.Errorf("%w: unknown alliance %q", season.ErrInvalid, c.Alliance)
	}
	return nil
}

// BeginTeleop does nothing: there is no message for robots.
func (*MatchScore) BeginTeleop(bool) string { return "" }

func sideResult(total int, side season.SideInput) season.SideResult {
	if side.Disqualified {
		total = 0
	}
	return season.SideResult{
		MatchPoints:   total,
		RankingValues: []int{total},
		Tiebreaks:     []season.Tiebreak{},
		Details:       map[string]any{},
	}
}

// Evaluate reads the score.
func (m *MatchScore) Evaluate(red, blue season.SideInput) season.Evaluation {
	return season.Evaluation{
		Red:   sideResult(m.Red, red),
		Blue:  sideResult(m.Blue, blue),
		WinRP: winRP,
		TieRP: tieRP,
	}
}

// Breakdown returns one alliance in the upload format.
func (*MatchScore) Breakdown(_ season.Alliance, totals season.Totals, includeRP bool) map[string]any {
	breakdown := map[string]any{
		"matchPoints":    totals.MatchPoints,
		"foulPoints":     totals.FoulPoints,
		"minorFoulCount": totals.MinorFouls,
		"majorFoulCount": totals.MajorFouls,
		"totalPoints":    totals.Score,
	}
	if includeRP {
		breakdown["rp"] = totals.RankingPoints
	}
	return breakdown
}
