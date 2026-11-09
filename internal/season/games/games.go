// Package games lists every game this build can run.
package games

import (
	"slices"

	"github.com/penguin04172/rallypilot-fms/internal/season"
	"github.com/penguin04172/rallypilot-fms/internal/season/frc2026"
	"github.com/penguin04172/rallypilot-fms/internal/season/generic"
)

var all = []season.Game{frc2026.Game{}, generic.Game{}}

// All returns the available games.
func All() []season.Game {
	return slices.Clone(all)
}

// Lookup finds a game by ID.
func Lookup(id string) (season.Game, bool) {
	for _, game := range all {
		if game.Info().ID == id {
			return game, true
		}
	}
	return nil, false
}

// IsSensorCommand reports whether any game treats a command as field hardware.
func IsSensorCommand(name string) bool {
	for _, game := range all {
		if slices.Contains(game.Info().SensorCommands, name) {
			return true
		}
	}
	return false
}
