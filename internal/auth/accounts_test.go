package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const testPassword = "correct-password"

func TestFirstAdminIsSetUpOnce(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	if needed, err := service.NeedsSetup(ctx); err != nil || !needed {
		t.Fatalf("a new database needs setup: %v %v", needed, err)
	}
	if _, err := service.SetUpAdmin(ctx, "short"); !errors.Is(err, ErrInvalidUser) {
		t.Errorf("short password: %v", err)
	}
	admin, err := service.SetUpAdmin(ctx, testPassword)
	if err != nil || admin.Username != "admin" || admin.Role != RoleAdmin {
		t.Fatalf("setup: %+v %v", admin, err)
	}
	if _, err := service.SetUpAdmin(ctx, testPassword); !errors.Is(err, ErrSetupDone) {
		t.Errorf("second setup: %v", err)
	}
	if needed, _ := service.NeedsSetup(ctx); needed {
		t.Error("setup should be done")
	}
}

func TestResetAdminRecoversAccess(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	created, err := service.ResetAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := service.Login(ctx, "admin", created); err != nil {
		t.Fatalf("reset creates a missing admin: %v", err)
	}
	// A disabled, demoted admin comes back as an enabled administrator.
	other, _ := service.CreateUser(ctx, "chief", testPassword, RoleAdmin)
	admins, _ := service.ListUsers(ctx)
	adminID := admins[0].ID
	if _, err := service.UpdateUser(ctx, other, adminID, UserChange{Role: ptr(RoleReferee), Disabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	token, _, _, _ := service.Login(ctx, "chief", testPassword)
	recovered, err := service.ResetAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, user, _, err := service.Login(ctx, "admin", recovered); err != nil || user.Role != RoleAdmin {
		t.Fatalf("recovered admin: %+v %v", user, err)
	}
	if _, err := service.Authenticate(ctx, token); err != nil {
		t.Errorf("other accounts keep their sessions: %v", err)
	}
}

func ptr[T any](value T) *T { return &value }

func TestGeneratedPasswordsAreEasyToType(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		password, err := GeneratePassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(password) != generatedPasswordLength || seen[password] {
			t.Fatalf("password %q", password)
		}
		seen[password] = true
		for _, character := range password {
			if !strings.ContainsRune(passwordAlphabet, character) {
				t.Fatalf("password %q has %q outside the alphabet", password, character)
			}
		}
	}
}

func TestUpdateUserGuards(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	admin, _ := service.CreateUser(ctx, "admin", testPassword, RoleAdmin)
	referee, _ := service.CreateUser(ctx, "ref1", testPassword, RoleReferee)

	if _, err := service.UpdateUser(ctx, admin, admin.ID, UserChange{Disabled: ptr(true)}); !errors.Is(err, ErrOwnAccount) {
		t.Errorf("disable yourself: %v", err)
	}
	if _, err := service.UpdateUser(ctx, admin, admin.ID, UserChange{Role: ptr(RoleFTA)}); !errors.Is(err, ErrOwnAccount) {
		t.Errorf("demote yourself: %v", err)
	}
	if _, err := service.UpdateUser(ctx, admin, referee.ID, UserChange{Role: ptr(Role("boss"))}); !errors.Is(err, ErrInvalidUser) {
		t.Errorf("unknown role: %v", err)
	}
	if _, err := service.UpdateUser(ctx, admin, 999, UserChange{Disabled: ptr(true)}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}

	// The last administrator cannot be demoted by another administrator either.
	second, _ := service.CreateUser(ctx, "chief", testPassword, RoleAdmin)
	if _, err := service.UpdateUser(ctx, second, admin.ID, UserChange{Role: ptr(RoleFTA)}); err != nil {
		t.Fatalf("demote one of two admins: %v", err)
	}
	if _, err := service.UpdateUser(ctx, admin, second.ID, UserChange{Disabled: ptr(true)}); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("disable the last admin: %v", err)
	}

	// A changed account is signed out at once.
	token, _, _, _ := service.Login(ctx, "ref1", testPassword)
	updated, err := service.UpdateUser(ctx, second, referee.ID, UserChange{Role: ptr(RoleScorer)})
	if err != nil || updated.Role != RoleScorer {
		t.Fatalf("change role: %+v %v", updated, err)
	}
	if _, err := service.Authenticate(ctx, token); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session survived a role change: %v", err)
	}
}

func TestScorerAllianceBinding(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	admin, _ := service.CreateUser(ctx, "admin", testPassword, RoleAdmin)
	scorer, _ := service.CreateUser(ctx, "scorer1", testPassword, RoleScorer)
	token, _, _, _ := service.Login(ctx, "scorer1", testPassword)
	if _, err := service.UpdateUser(ctx, admin, scorer.ID, UserChange{Alliance: ptr("green")}); !errors.Is(err, ErrInvalidUser) {
		t.Errorf("unknown alliance: %v", err)
	}
	if _, err := service.UpdateUser(ctx, admin, scorer.ID, UserChange{Alliance: ptr("red")}); err != nil {
		t.Fatal(err)
	}
	// Binding the side keeps the scorer signed in, and takes effect at once.
	user, err := service.Authenticate(ctx, token)
	if err != nil || user.Alliance != "red" {
		t.Fatalf("after binding: %+v %v", user, err)
	}
	// Another role has no side.
	changed, err := service.UpdateUser(ctx, admin, scorer.ID, UserChange{Role: ptr(RoleReferee)})
	if err != nil || changed.Alliance != "" {
		t.Fatalf("role change kept the side: %+v %v", changed, err)
	}
}

func TestPasswordChanges(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	user, _ := service.CreateUser(ctx, "ref1", testPassword, RoleReferee)
	tablet, _, _, _ := service.Login(ctx, "ref1", testPassword)
	phone, _, _, _ := service.Login(ctx, "ref1", testPassword)

	if err := service.ChangeOwnPassword(ctx, user, tablet, "wrong-password", "new-password-1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong current password: %v", err)
	}
	if err := service.ChangeOwnPassword(ctx, user, tablet, testPassword, "short"); !errors.Is(err, ErrInvalidUser) {
		t.Errorf("short new password: %v", err)
	}
	if err := service.ChangeOwnPassword(ctx, user, tablet, testPassword, "new-password-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, tablet); err != nil {
		t.Errorf("the device that changed the password stays signed in: %v", err)
	}
	if _, err := service.Authenticate(ctx, phone); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("other devices are signed out: %v", err)
	}

	if err := service.SetPassword(ctx, user.ID, "admin-reset-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, tablet); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("a reset signs the account out everywhere: %v", err)
	}
	if _, _, _, err := service.Login(ctx, "ref1", "admin-reset-1"); err != nil {
		t.Errorf("login with the reset password: %v", err)
	}
	if err := service.SetPassword(ctx, 999, "admin-reset-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
}

func TestIdleTimeoutAndMaximumLifetime(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	if _, err := service.CreateUser(ctx, "ref1", testPassword, RoleReferee); err != nil {
		t.Fatal(err)
	}
	if err := service.SetIdleMinutes(ctx, MinIdleMinutes-1); !errors.Is(err, ErrInvalidUser) {
		t.Errorf("idle time below the minimum: %v", err)
	}
	if err := service.SetIdleMinutes(ctx, MinIdleMinutes); err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1_800_000_000, 0)
	clock := start
	service.now = func() time.Time { return clock }
	token, _, _, _ := service.Login(ctx, "ref1", testPassword)

	// Using the session every two hours keeps it alive past the idle time...
	for hours := 2; hours <= 16; hours += 2 {
		clock = start.Add(time.Duration(hours) * time.Hour)
		if _, err := service.Authenticate(ctx, token); err != nil {
			t.Fatalf("active session ended at %d h: %v", hours, err)
		}
	}
	// ...but not past the maximum lifetime.
	clock = start.Add(SessionMaxLifetime + time.Minute)
	if _, err := service.Authenticate(ctx, token); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session outlived the maximum: %v", err)
	}

	// An unused session ends after the idle time.
	clock = start
	idle, _, _, _ := service.Login(ctx, "ref1", testPassword)
	clock = start.Add(time.Duration(MinIdleMinutes)*time.Minute + time.Minute)
	if _, err := service.Authenticate(ctx, idle); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("idle session survived: %v", err)
	}
}

// TestSessionActiveDoesNotKeepSessionAlive lets a live page check its login
// as often as it likes without stopping the idle timeout.
func TestSessionActiveDoesNotKeepSessionAlive(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	if _, err := service.CreateUser(ctx, "ref1", testPassword, RoleReferee); err != nil {
		t.Fatal(err)
	}
	if err := service.SetIdleMinutes(ctx, MinIdleMinutes); err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1_800_000_000, 0)
	clock := start
	service.now = func() time.Time { return clock }
	token, _, _, _ := service.Login(ctx, "ref1", testPassword)

	idle := time.Duration(MinIdleMinutes) * time.Minute
	for elapsed := time.Duration(0); elapsed < idle; elapsed += 10 * time.Minute {
		clock = start.Add(elapsed)
		if active, err := service.SessionActive(ctx, token); err != nil || !active {
			t.Fatalf("session inactive after %v: %v %v", elapsed, active, err)
		}
	}
	clock = start.Add(idle + time.Minute)
	if active, err := service.SessionActive(ctx, token); err != nil || active {
		t.Errorf("checks kept an idle session alive: %v %v", active, err)
	}
	if active, err := service.SessionActive(ctx, "unknown"); err != nil || active {
		t.Errorf("unknown token: %v %v", active, err)
	}
}

func TestAuditFilter(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	for _, entry := range [][2]string{
		{"keeper", "match.load"}, {"keeper", "match.post"}, {"ref1", "login.succeeded"}, {"keeper", "match_ish"},
	} {
		if err := service.Audit(ctx, entry[0], entry[1], "", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := service.ListAudit(ctx, AuditFilter{})
	if len(all) != 4 || all[0].Action != "match_ish" {
		t.Fatalf("newest first: %+v", all)
	}
	// "match." is a prefix with a literal dot and underscore, not a pattern.
	matches, _ := service.ListAudit(ctx, AuditFilter{Action: "match."})
	if len(matches) != 2 {
		t.Errorf("action prefix: %+v", matches)
	}
	byActor, _ := service.ListAudit(ctx, AuditFilter{Actor: "ref1"})
	if len(byActor) != 1 {
		t.Errorf("actor: %+v", byActor)
	}
	older, _ := service.ListAudit(ctx, AuditFilter{BeforeID: all[1].ID, Limit: 1})
	if len(older) != 1 || older[0].ID != all[2].ID {
		t.Errorf("paging: %+v", older)
	}
}
