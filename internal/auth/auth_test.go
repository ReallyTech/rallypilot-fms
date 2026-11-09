package auth

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/store"
)

func newService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	service, err := NewService(db)
	if err != nil {
		t.Fatal(err)
	}
	return service, db
}

func TestBootstrapOnlyCreatesFirstAdmin(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)

	password, err := service.Bootstrap(ctx)
	if err != nil || password == "" {
		t.Fatalf("first bootstrap: password empty=%v err=%v", password == "", err)
	}
	if _, user, _, err := service.Login(ctx, "admin", password); err != nil || user.Role != RoleAdmin {
		t.Fatalf("login as bootstrap admin: role=%q err=%v", user.Role, err)
	}

	second, err := service.Bootstrap(ctx)
	if err != nil || second != "" {
		t.Fatalf("second bootstrap must not create an account: err=%v", err)
	}
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	ctx := context.Background()
	service, db := newService(t)
	if _, err := service.CreateUser(ctx, "ref", "correct-password", RoleHeadRef); err != nil {
		t.Fatal(err)
	}

	cases := map[string][2]string{
		"wrong password": {"ref", "wrong-password"},
		"unknown user":   {"nobody", "correct-password"},
	}
	for name, credentials := range cases {
		if _, _, _, err := service.Login(ctx, credentials[0], credentials[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s: err = %v", name, err)
		}
	}

	if _, err := db.Exec(`UPDATE users SET disabled = 1 WHERE username = 'ref'`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := service.Login(ctx, "ref", "correct-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("disabled user: err = %v", err)
	}
}

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	service, db := newService(t)
	if _, err := service.CreateUser(ctx, "fta", "correct-password", RoleFTA); err != nil {
		t.Fatal(err)
	}
	token, _, _, err := service.Login(ctx, "fta", "correct-password")
	if err != nil {
		t.Fatal(err)
	}

	var stored int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, token).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Error("raw session token was stored in the database")
	}

	if user, err := service.Authenticate(ctx, token); err != nil || user.Username != "fta" {
		t.Fatalf("authenticate: user=%q err=%v", user.Username, err)
	}

	realNow := service.now
	service.now = func() time.Time { return realNow().Add(SessionLifetime + time.Minute) }
	if _, err := service.Authenticate(ctx, token); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("expired session: err = %v", err)
	}
	service.now = realNow

	if err := service.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, token); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("after logout: err = %v", err)
	}
}

func TestCreateUserValidates(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)

	invalid := []struct {
		username, password string
		role               Role
	}{
		{"", "correct-password", RoleReferee},
		{"a", "short", RoleReferee},
		{"a", "correct-password", Role("superuser")},
	}
	for _, c := range invalid {
		if _, err := service.CreateUser(ctx, c.username, c.password, c.role); !errors.Is(err, ErrInvalidUser) {
			t.Errorf("CreateUser(%q, role %q): err = %v", c.username, c.role, err)
		}
	}

	if _, err := service.CreateUser(ctx, "Referee", "correct-password", RoleReferee); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateUser(ctx, "referee", "correct-password", RoleReferee); !errors.Is(err, ErrUsernameTaken) {
		t.Errorf("case-insensitive duplicate: err = %v", err)
	}
}

func TestCanTreatsAdminAsAllRoles(t *testing.T) {
	if !(User{Role: RoleAdmin}).Can(RoleReferee) {
		t.Error("admin should pass any role check")
	}
	if (User{Role: RoleReferee}).Can(RoleFTA) {
		t.Error("referee should not pass an FTA check")
	}
}
