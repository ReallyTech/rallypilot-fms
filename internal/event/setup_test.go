package event_test

import (
	"context"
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
