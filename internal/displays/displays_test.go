package displays

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func openStore(t *testing.T) (context.Context, Store) {
	t.Helper()
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "event.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return ctx, Store{Database: database}
}

func TestHealingAndValidation(t *testing.T) {
	ctx, screens := openStore(t)
	display := Display{ID: "pit-1", Type: "audience", Params: map[string]string{"background": "00ff00", "preview": "half"}}
	if _, err := screens.Resolve(ctx, display); err != nil {
		t.Fatal(err)
	}
	display.Type = "wall"
	saved, err := screens.Resolve(ctx, display)
	if err != nil || saved.Type != "audience" {
		t.Fatalf("database must win: %+v %v", saved, err)
	}
	for _, invalid := range []Display{
		{ID: "../bad", Type: "wall"},
		{ID: "safe", Type: "unknown"},
		{ID: "safe", Type: "wall", Params: map[string]string{"background": "url(evil)"}},
		{ID: "safe", Type: "wall", Params: map[string]string{"unknown": "1"}},
		{ID: "safe", Type: "sponsors", Params: map[string]string{"seconds": "0"}},
		{ID: "safe", Type: "station", Params: map[string]string{"station": "R4"}},
		{ID: "safe", Type: "audience", Params: map[string]string{"preview": "quarter"}},
	} {
		if Validate(invalid) == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
}

func TestUnknownNameWaitsToBePaired(t *testing.T) {
	ctx, screens := openStore(t)
	resolved, err := screens.Resolve(ctx, Display{ID: "pit-9"})
	if err != nil || resolved.Type != "" {
		t.Fatalf("resolved = %+v, %v", resolved, err)
	}
	stored, err := screens.List(ctx)
	if err != nil || len(stored) != 0 {
		t.Errorf("stored = %+v, %v", stored, err)
	}
	if _, err := screens.Resolve(ctx, Display{ID: "../bad"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad name: %v", err)
	}
}

func TestLoginFreeHealingIsBounded(t *testing.T) {
	ctx, screens := openStore(t)
	for i := range maxStored {
		if _, err := screens.Resolve(ctx, Display{ID: fmt.Sprintf("d%d", i), Type: "wall"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := screens.Resolve(ctx, Display{ID: "one-more", Type: "wall"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("past the limit: %v", err)
	}
	// An existing display still connects.
	if _, err := screens.Resolve(ctx, Display{ID: "d0"}); err != nil {
		t.Errorf("existing display: %v", err)
	}
}

func TestDeleteRemoves(t *testing.T) {
	ctx, screens := openStore(t)
	display := Display{ID: "pit-1", Type: "rankings"}
	if err := screens.Save(ctx, display); err != nil {
		t.Fatal(err)
	}
	if err := screens.Delete(ctx, "pit-1"); err != nil {
		t.Fatal(err)
	}
	stored, err := screens.List(ctx)
	if err != nil || len(stored) != 0 {
		t.Errorf("stored = %+v, %v", stored, err)
	}
}
