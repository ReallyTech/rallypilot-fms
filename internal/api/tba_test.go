package api

import (
	"context"
	"database/sql"
	"net/http"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/tbaimport"
	"github.com/penguin04172/rallypilot-fms/internal/tbasim"
)

func TestTBAAvatarPublic(t *testing.T) {
	h := newHarness(t)
	db := h.server.DB.(*sql.DB)
	if err := h.server.Events.SaveTeams(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO teams(number,name) VALUES(254,'Team 254')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO team_avatars(team,png,updated_at) VALUES(254,?,0)`, tbasim.SamplePNG()); err != nil {
		t.Fatal(err)
	}
	h.server.TBAImport = tbaimport.New(db, h.server.Events, "", nil)
	h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/teams/254/avatar", "", 200)
	h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/teams/999/avatar", "", 404)
}
