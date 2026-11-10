package tbaimport

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
	"github.com/penguin04172/rallypilot-fms/internal/store"
	"github.com/penguin04172/rallypilot-fms/internal/tbasim"
)

func TestImport(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	events := event.NewStore(db)
	if err := events.SaveTeams(ctx, []event.Team{{Number: 254, City: "本地", RobotName: "Our Name"}, {Number: 999}}); err != nil {
		t.Fatal(err)
	}
	simulator := tbasim.New(tbasim.Options{ReadKey: "key"})
	simulator.AddTeam(tbasim.TeamRecord{Number: 254, Nickname: "Cheesy Poofs", Name: "Sponsor", City: "San Jose", AvatarPNG: tbasim.SamplePNG()})
	server := httptest.NewServer(simulator)
	defer server.Close()
	importer := New(db, events, server.URL, server.Client())
	if _, err := importer.Import(ctx, ImportOptions{}); !errors.Is(err, event.ErrInvalid) {
		t.Fatal(err)
	}
	if err := publish.SaveSettings(ctx, db, publish.Settings{TBA: publish.TBASettings{ReadKey: "key"}}); err != nil {
		t.Fatal(err)
	}
	reports, err := importer.Import(ctx, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !reports[0].Updated || !reports[0].Avatar || reports[1].Error == "" {
		t.Fatal(reports)
	}
	teams, _ := events.Teams(ctx)
	if teams[0].City != "本地" || teams[0].Name != "Sponsor" {
		t.Fatal(teams)
	}
	if _, err := importer.Avatar(ctx, 254); err != nil {
		t.Fatal(err)
	}
	if _, err := importer.Import(ctx, ImportOptions{Teams: []int{254}, Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	teams, _ = events.Teams(ctx)
	if teams[0].City != "San Jose" {
		t.Fatal(teams)
	}
	// TBA has no robot name for this team, so overwriting keeps ours.
	if teams[0].RobotName != "Our Name" {
		t.Fatalf("a field TBA leaves blank must not be cleared: %+v", teams[0])
	}
}
