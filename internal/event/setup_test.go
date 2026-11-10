package event_test

import (
	"context"
	"errors"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/store"
	"path/filepath"
	"testing"
)

func TestActivation(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	events := event.NewStore(database)
	if err := events.ActivateLevel(ctx, field.MatchQualification); err == nil {
		t.Fatal("activated empty level")
	}
	if err := events.SaveTeams(ctx, []event.Team{{Number: 1}, {Number: 2}}); err != nil {
		t.Fatal(err)
	}
	settings, err := events.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.TeamsPerAlliance = 1
	if err := events.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	request := event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 1, Seed: 1}
	if _, err := events.GenerateSchedule(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := events.ActivateLevel(ctx, field.MatchQualification); err != nil {
		t.Fatal(err)
	}
	active, err := event.LevelActive(ctx, database, field.MatchQualification)
	if err != nil || !active {
		t.Fatalf("activation: %v %v", active, err)
	}
	if _, err := events.GenerateSchedule(ctx, request); err != nil {
		t.Fatal(err)
	}
	active, err = event.LevelActive(ctx, database, field.MatchQualification)
	if err != nil || active {
		t.Fatal("regeneration did not deactivate")
	}
	visible, err := events.PublicMatches(ctx, field.MatchQualification)
	if err != nil || len(visible) != 0 {
		t.Fatal("inactive matches leaked")
	}
	if _, err := database.Exec(`INSERT INTO matches(match_key,match_type,number,label) VALUES('pf1','playoff',1,'Final')`); err != nil {
		t.Fatal(err)
	}
	active, err = event.LevelActive(ctx, database, field.MatchPlayoff)
	if err != nil || !active {
		t.Fatal("playoff not automatically active")
	}
}

func TestFieldOrientationIsSaved(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	events := event.NewStore(database)
	settings, err := events.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.RedOnLeft {
		t.Fatal("a new event should start with blue on the left, as Cheesy Arena shows it")
	}
	settings.RedOnLeft = true
	if err := events.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	saved, err := events.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.RedOnLeft {
		t.Fatal("red on the left was not saved")
	}
}

func TestAllianceSettingsLockOnceSelectionStarts(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	events := event.NewStore(database)
	settings, err := events.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.NumAlliances != 8 || settings.PlayoffFormat != event.PlayoffDoubleElimination {
		t.Fatalf("new event starts with %d alliances, %s; want 8, double elimination", settings.NumAlliances, settings.PlayoffFormat)
	}
	settings.NumAlliances = 4
	settings.PlayoffFormat = event.PlayoffSingleElimination
	if err := events.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	settings.NumAlliances = 9
	if err := events.SaveSettings(ctx, settings); !errors.Is(err, event.ErrInvalid) {
		t.Fatalf("9 alliances: got %v, want ErrInvalid", err)
	}

	if _, err := database.ExecContext(ctx, `INSERT INTO alliance_selection (id, document) VALUES (1, '{}')`); err != nil {
		t.Fatal(err)
	}
	settings.NumAlliances = 6
	if err := events.SaveSettings(ctx, settings); !errors.Is(err, event.ErrConflict) {
		t.Fatalf("changing the alliance count mid-selection: got %v, want ErrConflict", err)
	}
	settings.NumAlliances = 4
	settings.Name = "renamed"
	if err := events.SaveSettings(ctx, settings); err != nil {
		t.Fatalf("other settings must still save during selection: %v", err)
	}
}
