package reports

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func TestReportsPublishedState(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	events := event.NewStore(db)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	teams := []event.Team{}
	for index := 100; index < 106; index++ {
		teams = append(teams, event.Team{Number: index, Nickname: "Name, Team"})
	}
	must(events.SaveTeams(ctx, teams))
	_, err = events.GenerateSchedule(ctx, event.ScheduleRequest{Type: field.MatchQualification, MatchesPerTeam: 2, Seed: 1})
	must(err)
	must(events.ActivateLevel(ctx, field.MatchQualification))
	service := results.NewService(db)
	var firstTeams [field.NumStations]int
	for index, key := range []string{"qm1", "qm2"} {
		match, err := event.GetMatch(ctx, db, key)
		must(err)
		rules, err := results.LoadRules(ctx, db)
		must(err)
		session := scoring.NewSession()
		var red, blue [3]int
		copy(red[:], match.Teams[:3])
		copy(blue[:], match.Teams[3:])
		must(session.Begin(key, red, blue, nil, rules))
		args, _ := json.Marshal(map[string]int{"shift": 0, "delta": 3})
		must(session.ApplySeason("adjust_fuel", scoring.Red, args, 0))
		at := 84
		foulID, err := session.AddCalledFoul(scoring.Blue, true, scoring.FoulCall{CalledBy: "referee", MatchSec: &at})
		must(err)
		must(session.UpdateFoul(foulID, scoring.FoulChange{Major: true, Team: blue[0]}))
		must(session.SetCard(red[1], scoring.CardYellow))
		if index == 0 {
			firstTeams = match.Teams
		}
		document, err := session.Document()
		must(err)
		_, err = service.SaveDraft(ctx, match, document, 1000+int64(index)*500)
		must(err)
		must(service.UpdateDraft(ctx, document, "headref"))
		_, err = service.Commit(ctx, "")
		must(err)
		if index == 0 {
			_, err = service.Post(ctx)
			must(err)
		}
	}
	reportService := New(db)
	schedule, err := reportService.Build(ctx, "schedule-qualification")
	must(err)
	if len(schedule.Rows) != 2 || strings.Join(schedule.Notes, "") != "Matches per team: 2" {
		t.Fatalf("schedule: %+v", schedule)
	}
	report, err := reportService.Build(ctx, "results")
	must(err)
	if len(report.Rows) != 1 || report.Rows[0][0] != "Qualification 1" {
		t.Fatalf("results: %+v", report)
	}
	fouls, err := reportService.Build(ctx, "fouls-cards")
	must(err)
	wantFouls := [][]string{
		{"Qualification 1", "Blue", strconv.Itoa(firstTeams[3]), "Major foul", "", "referee", "1:24"},
		{"Qualification 1", "Red", strconv.Itoa(firstTeams[1]), "Yellow card", "", "", ""},
	}
	if fmt.Sprint(fouls.Rows) != fmt.Sprint(wantFouls) {
		t.Fatalf("fouls and cards: %v", fouls.Rows)
	}
	rankings, err := reportService.Build(ctx, "rankings")
	must(err)
	rules, err := results.LoadRules(ctx, db)
	must(err)
	for index, column := range rules.Game.Info().RankingColumns {
		if rankings.Columns[index+3] != column.Short {
			t.Fatal(rankings.Columns)
		}
	}
	teamsReport, err := reportService.Build(ctx, "teams")
	must(err)
	var output bytes.Buffer
	must(WriteCSV(&output, teamsReport, false))
	if !strings.HasPrefix(output.String(), "\xef\xbb\xbf") || !strings.Contains(output.String(), `"Name, Team"`) {
		t.Fatal("incorrect CSV encoding")
	}
	output.Reset()
	must(WriteCSV(&output, Report{Rows: [][]string{{"254", "key"}}}, true))
	if output.String() != "254,key\r\n" {
		t.Fatal("incorrect kiosk format")
	}
}
func TestMatchName(t *testing.T) {
	for _, test := range []struct{ label, want string }{{"Final-2", "Final Match 2"}, {"M3", "M3"}, {"QF1-2", "QF1 Match 2"}} {
		t.Run(test.label, func(t *testing.T) {
			if got := MatchName(event.Match{Type: field.MatchPlayoff, Label: test.label}); got != test.want {
				t.Fatal(got)
			}
		})
	}
}
