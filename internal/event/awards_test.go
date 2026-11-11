package event_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func newAwardStore(t *testing.T) (*event.Store, context.Context, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	events := event.NewStore(db)
	if err := events.SaveTeams(ctx, []event.Team{{Number: 254, Nickname: "Cheesy Poofs"}, {Number: 1678}}); err != nil {
		t.Fatal(err)
	}
	return events, ctx, db
}

func captionTexts(t *testing.T, events *event.Store, ctx context.Context) []string {
	t.Helper()
	captions, err := events.LowerThirds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, len(captions))
	for i, caption := range captions {
		texts[i] = caption.TopText + "|" + caption.BottomText
	}
	return texts
}

func TestSavingAnAwardKeepsItsLowerThirdsInPlace(t *testing.T) {
	events, ctx, _ := newAwardStore(t)
	if _, err := events.SaveLowerThird(ctx, event.LowerThird{TopText: "Welcome"}); err != nil {
		t.Fatal(err)
	}
	safety, err := events.SaveAward(ctx, event.Award{Name: "Safety", Person: "Pat"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := events.SaveLowerThird(ctx, event.LowerThird{TopText: "Thanks", BottomText: "Volunteers"}); err != nil {
		t.Fatal(err)
	}

	// Changing the winner rewrites its captions where they already were.
	safety.Team = 254
	if _, err := events.SaveAward(ctx, safety); err != nil {
		t.Fatal(err)
	}
	want := []string{"Welcome|", "Safety|", "Safety|Pat – Team 254, Cheesy Poofs", "Thanks|Volunteers"}
	if got := captionTexts(t, events, ctx); !slices.Equal(got, want) {
		t.Fatalf("captions = %q, want %q", got, want)
	}

	if err := events.DeleteAward(ctx, safety.Key); err != nil {
		t.Fatal(err)
	}
	if got := captionTexts(t, events, ctx); !slices.Equal(got, []string{"Welcome|", "Thanks|Volunteers"}) {
		t.Fatalf("deleting an award should remove its captions: %q", got)
	}
}

func TestAwardsAreRefusedForUnknownTeamsOrBlankNames(t *testing.T) {
	events, ctx, _ := newAwardStore(t)
	for _, award := range []event.Award{{Name: " "}, {Name: "Spirit", Team: 9999}} {
		if _, err := events.SaveAward(ctx, award); err == nil {
			t.Errorf("award %+v should be refused", award)
		}
	}
	if _, err := events.PublishAwards(ctx); err == nil {
		t.Error("uploading no awards should be refused")
	}
}

func TestLowerThirdsMoveUpAndDown(t *testing.T) {
	events, ctx, _ := newAwardStore(t)
	ids := []int64{}
	for _, text := range []string{"A", "B", "C"} {
		saved, err := events.SaveLowerThird(ctx, event.LowerThird{TopText: text})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.ID)
	}
	if err := events.MoveLowerThird(ctx, ids[2], true); err != nil {
		t.Fatal(err)
	}
	if err := events.MoveLowerThird(ctx, ids[0], true); err != nil {
		t.Fatal(err)
	}
	if got := captionTexts(t, events, ctx); !slices.Equal(got, []string{"A|", "C|", "B|"}) {
		t.Fatalf("after moves: %q", got)
	}
	if _, err := events.SaveLowerThird(ctx, event.LowerThird{}); err == nil {
		t.Error("an empty caption should be refused")
	}
}

func TestPlayoffAwardsFollowTheFinishingAlliances(t *testing.T) {
	events, ctx, db := newAwardStore(t)
	if err := event.ReplacePlayoffAwards(ctx, db, []int{254}, []int{1678}); err != nil {
		t.Fatal(err)
	}
	awards, err := events.ListAwards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(awards) != 2 || awards[0].Kind != event.AwardFinalist || awards[1].Name != "Winner" {
		t.Fatalf("awards: %+v", awards)
	}

	// A rename sticks while the same teams finish; a replayed final removes them.
	awards[1].Name = "冠軍"
	if _, err := events.SaveAward(ctx, awards[1]); err != nil {
		t.Fatal(err)
	}
	if err := event.ReplacePlayoffAwards(ctx, db, []int{254}, []int{1678}); err != nil {
		t.Fatal(err)
	}
	if renamed, _ := events.ListAwards(ctx); renamed[1].Name != "冠軍" {
		t.Errorf("rename was lost: %+v", renamed)
	}
	if err := event.ReplacePlayoffAwards(ctx, db, nil, nil); err != nil {
		t.Fatal(err)
	}
	if left, _ := events.ListAwards(ctx); len(left) != 0 {
		t.Errorf("awards left after the final was undone: %+v", left)
	}
	if got := captionTexts(t, events, ctx); len(got) != 0 {
		t.Errorf("captions left: %q", got)
	}
}
