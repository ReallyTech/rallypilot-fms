package displays

import (
	"context"
	"github.com/penguin04172/rallypilot-fms/internal/store"
	"path/filepath"
	"testing"
)

func TestHealingAndValidation(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	screens := Store{Database: database}
	display := Display{ID: "pit-1", Type: "audience", Params: map[string]string{"background": "00ff00"}}
	if _, err = screens.Resolve(ctx, display); err != nil {
		t.Fatal(err)
	}
	display.Type = "wall"
	saved, err := screens.Resolve(ctx, display)
	if err != nil || saved.Type != "audience" {
		t.Fatalf("database must win: %+v %v", saved, err)
	}
	for _, invalid := range []Display{{ID: "../bad", Type: "wall"}, {ID: "safe", Type: "unknown"}, {ID: "safe", Type: "wall", Params: map[string]string{"background": "url(evil)"}}, {ID: "safe", Type: "sponsors", Params: map[string]string{"seconds": "0"}}} {
		if Validate(invalid) == nil {
			t.Fatalf("accepted %+v", invalid)
		}
	}
}
