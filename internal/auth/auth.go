// Package auth manages operator accounts, sessions and the audit log.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Role is an operator's job at the event.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleFTA   Role = "fta"
	// RoleScorekeeper runs the match: loading, Commit and Post. Its screens call it 場控.
	RoleScorekeeper Role = "scorekeeper"
	RoleHeadRef     Role = "head_ref"
	// RoleReferee calls fouls and cards.
	RoleReferee Role = "referee"
	// RoleScorer enters the game's own scoring, such as fuel and climbs.
	RoleScorer Role = "scorer"
)

// Roles lists every role, in the order screens show them.
var Roles = []Role{RoleAdmin, RoleFTA, RoleScorekeeper, RoleHeadRef, RoleReferee, RoleScorer}

func validRole(role Role) bool {
	for _, known := range Roles {
		if role == known {
			return true
		}
	}
	return false
}

// Session timing. A session ends after IdleMinutes without activity, and in any
// case SessionMaxLifetime after sign-in.
const (
	SessionMaxLifetime = 18 * time.Hour
	DefaultIdleMinutes = 240
	MinIdleMinutes     = 180
	MaxIdleMinutes     = 360
	// lastSeenWriteInterval limits how often activity is written, so every
	// request does not cost a database write.
	lastSeenWriteInterval = time.Minute
)

const (
	minPasswordBytes        = 8
	maxPasswordBytes        = 72 // bcrypt's input limit.
	maxUsernameBytes        = 64
	generatedPasswordLength = 12
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthenticated    = errors.New("unauthenticated")
	ErrUsernameTaken      = errors.New("username taken")
	ErrInvalidUser        = errors.New("invalid user")
	ErrNotFound           = errors.New("account not found")
	// ErrLastAdmin refuses a change that would leave no active administrator.
	ErrLastAdmin = errors.New("last active administrator")
	// ErrOwnAccount refuses disabling yourself or changing your own role.
	ErrOwnAccount = errors.New("own account")
	// ErrSetupDone refuses first-run setup once any account exists.
	ErrSetupDone = errors.New("setup already done")
)

// User is an operator account. It never carries the password hash.
type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     Role   `json:"role"`
	Disabled bool   `json:"disabled"`
	// Alliance binds a scorer to "red" or "blue"; empty lets them score either side.
	Alliance string `json:"alliance,omitempty"`
	// LastLoginAt is Unix seconds, zero when the account never signed in.
	LastLoginAt int64 `json:"lastLoginAt,omitempty"`
}

// Can reports whether the user holds one of roles. Admin can do everything.
func (u User) Can(roles ...Role) bool {
	if u.Role == RoleAdmin {
		return true
	}
	for _, role := range roles {
		if u.Role == role {
			return true
		}
	}
	return false
}

// Service implements account and session operations on the database.
type Service struct {
	db        *sql.DB
	dummyHash []byte
	now       func() time.Time
}

// NewService returns a Service backed by db.
func NewService(db *sql.DB) (*Service, error) {
	// Compared against when the username is unknown, so response time does
	// not reveal which usernames exist.
	dummyHash, err := bcrypt.GenerateFromPassword([]byte("rallypilot-dummy"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Service{db: db, dummyHash: dummyHash, now: time.Now}, nil
}

// passwordAlphabet leaves out characters that are easy to confuse on a printed
// sheet or a tablet keyboard (0 and o, 1, l and i), and needs no shift key.
const passwordAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// GeneratePassword returns a random password that is easy to type and read out:
// 12 characters from a 31-character alphabet, about 59 bits.
func GeneratePassword() (string, error) {
	random := make([]byte, generatedPasswordLength)
	password := make([]byte, generatedPasswordLength)
	for filled := 0; filled < generatedPasswordLength; {
		if _, err := rand.Read(random); err != nil {
			return "", err
		}
		for _, value := range random {
			// Values past the last whole multiple of the alphabet would favour its
			// first characters, so they are drawn again.
			if int(value) >= 256-256%len(passwordAlphabet) || filled == generatedPasswordLength {
				continue
			}
			password[filled] = passwordAlphabet[int(value)%len(passwordAlphabet)]
			filled++
		}
	}
	return string(password), nil
}

// NeedsSetup reports whether no account exists yet, so the first administrator
// must be set up on the FMS machine itself.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, err
	}
	return count == 0, nil
}

// SetUpAdmin creates the first administrator, named admin, with the password the
// person at the FMS machine chose. It only works while no account exists.
func (s *Service) SetUpAdmin(ctx context.Context, password string) (User, error) {
	needed, err := s.NeedsSetup(ctx)
	if err != nil {
		return User{}, err
	}
	if !needed {
		return User{}, ErrSetupDone
	}
	return s.CreateUser(ctx, "admin", password, RoleAdmin)
}

// ResetAdmin is the recovery path for a lost administrator password, run on the
// FMS machine: it gives the admin account a new random password, makes sure it
// is an enabled administrator, creating it if needed, and ends its sessions.
func (s *Service) ResetAdmin(ctx context.Context) (string, error) {
	password, err := GeneratePassword()
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO users (username, password_hash, role, created_at)
		VALUES ('admin', ?, 'admin', ?)
		ON CONFLICT (username) DO UPDATE SET password_hash = excluded.password_hash, role = 'admin', disabled = 0`,
		string(hash), s.now().Unix()); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE username = 'admin')`); err != nil {
		return "", err
	}
	return password, tx.Commit()
}

func checkPassword(password string) error {
	if len(password) < minPasswordBytes || len(password) > maxPasswordBytes {
		return fmt.Errorf("%w: password must be %d-%d bytes", ErrInvalidUser, minPasswordBytes, maxPasswordBytes)
	}
	return nil
}

// CreateUser adds an account after validating its fields.
func (s *Service) CreateUser(ctx context.Context, username, password string, role Role) (User, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > maxUsernameBytes {
		return User{}, fmt.Errorf("%w: username must be 1-%d bytes", ErrInvalidUser, maxUsernameBytes)
	}
	if err := checkPassword(password); err != nil {
		return User{}, err
	}
	if !validRole(role) {
		return User{}, fmt.Errorf("%w: unknown role %q", ErrInvalidUser, role)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, role, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (username) DO NOTHING`,
		username, string(hash), string(role), s.now().Unix())
	if err != nil {
		return User{}, err
	}
	if inserted, err := result.RowsAffected(); err != nil {
		return User{}, err
	} else if inserted == 0 {
		return User{}, ErrUsernameTaken
	}
	id, err := result.LastInsertId()
	if err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, Role: role}, nil
}

// ListUsers returns every account ordered by username.
func (s *Service) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, username, role, disabled, alliance, last_login_at FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := []User{}
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.Username, &user.Role, &user.Disabled, &user.Alliance, &user.LastLoginAt); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func getUser(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64) (User, error) {
	var user User
	err := q.QueryRowContext(ctx, `SELECT id, username, role, disabled, alliance, last_login_at FROM users WHERE id = ?`, id).
		Scan(&user.ID, &user.Username, &user.Role, &user.Disabled, &user.Alliance, &user.LastLoginAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return user, err
}

// UserChange is an administrator's edit of an account; nil fields stay as they are.
type UserChange struct {
	Role     *Role
	Disabled *bool
	// Alliance binds a scorer to "red" or "blue", or "" for either side.
	Alliance *string
}

// UpdateUser changes an account's role or disables it. The actor cannot disable
// or change the role of their own account, and at least one active administrator
// must remain. A changed account is signed out everywhere, so the change takes
// effect at once.
func (s *Service) UpdateUser(ctx context.Context, actor User, id int64, change UserChange) (User, error) {
	if change.Role != nil && !validRole(*change.Role) {
		return User{}, fmt.Errorf("%w: unknown role %q", ErrInvalidUser, *change.Role)
	}
	if change.Alliance != nil && *change.Alliance != "" && *change.Alliance != "red" && *change.Alliance != "blue" {
		return User{}, fmt.Errorf("%w: unknown alliance %q", ErrInvalidUser, *change.Alliance)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	user, err := getUser(ctx, tx, id)
	if err != nil {
		return User{}, err
	}
	changed := false
	if change.Role != nil && *change.Role != user.Role {
		if id == actor.ID {
			return User{}, ErrOwnAccount
		}
		user.Role = *change.Role
		changed = true
	}
	if change.Disabled != nil && *change.Disabled != user.Disabled {
		if id == actor.ID {
			return User{}, ErrOwnAccount
		}
		user.Disabled = *change.Disabled
		changed = true
	}
	// Only a scorer has a side; the binding takes effect on the next request
	// without signing the scorer out.
	alliance := user.Alliance
	if change.Alliance != nil {
		alliance = *change.Alliance
	}
	if user.Role != RoleScorer {
		alliance = ""
	}
	allianceChanged := alliance != user.Alliance
	user.Alliance = alliance
	if !changed && !allianceChanged {
		return user, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET role = ?, disabled = ?, alliance = ? WHERE id = ?`,
		string(user.Role), user.Disabled, user.Alliance, id); err != nil {
		return User{}, err
	}
	if !changed {
		return user, tx.Commit()
	}
	var activeAdmins int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`).
		Scan(&activeAdmins); err != nil {
		return User{}, err
	}
	if activeAdmins == 0 {
		return User{}, ErrLastAdmin
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
		return User{}, err
	}
	return user, tx.Commit()
}

// SetPassword is an administrator resetting someone's password. Every session of
// that account ends.
func (s *Service) SetPassword(ctx context.Context, id int64, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, string(hash), id)
	if err != nil {
		return err
	}
	if updated, err := result.RowsAffected(); err != nil {
		return err
	} else if updated == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ChangeOwnPassword lets anyone change their own password after proving the
// current one. Their other sessions end; the session making the change stays.
func (s *Service) ChangeOwnPassword(ctx context.Context, user User, currentToken, current, replacement string) error {
	if err := checkPassword(replacement); err != nil {
		return err
	}
	var hash string
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, user.ID).Scan(&hash); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) != nil {
		return ErrInvalidCredentials
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(replacement), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, string(newHash), user.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`,
		user.ID, hashToken(currentToken)); err != nil {
		return err
	}
	return tx.Commit()
}

// IdleMinutes is how long a session may go unused.
func (s *Service) IdleMinutes(ctx context.Context) (int, error) {
	var minutes int
	err := s.db.QueryRowContext(ctx, `SELECT session_idle_minutes FROM auth_settings WHERE id = 1`).Scan(&minutes)
	return minutes, err
}

// SetIdleMinutes changes how long a session may go unused.
func (s *Service) SetIdleMinutes(ctx context.Context, minutes int) error {
	if minutes < MinIdleMinutes || minutes > MaxIdleMinutes {
		return fmt.Errorf("%w: idle time must be %d-%d minutes", ErrInvalidUser, MinIdleMinutes, MaxIdleMinutes)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE auth_settings SET session_idle_minutes = ? WHERE id = 1`, minutes)
	return err
}

// Login verifies credentials and opens a session, returning its secret token and
// when the session ends at the latest.
func (s *Service) Login(ctx context.Context, username, password string) (string, User, time.Time, error) {
	var user User
	var hash string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, role, disabled, alliance, password_hash FROM users WHERE username = ?`,
		strings.TrimSpace(username)).Scan(&user.ID, &user.Username, &user.Role, &user.Disabled, &user.Alliance, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return "", User{}, time.Time{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil || user.Disabled {
		return "", User{}, time.Time{}, ErrInvalidCredentials
	}

	token, err := randomToken(32)
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	now := s.now()
	expires := now.Add(SessionMaxLifetime)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return "", User{}, time.Time{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at) VALUES (?, ?, ?, ?, ?)`,
		hashToken(token), user.ID, now.Unix(), expires.Unix(), now.Unix()); err != nil {
		return "", User{}, time.Time{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, now.Unix(), user.ID); err != nil {
		return "", User{}, time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", User{}, time.Time{}, err
	}
	user.LastLoginAt = now.Unix()
	return token, user, expires, nil
}

// Authenticate resolves a session token to its active user. A session unused
// for longer than the idle time, or older than the maximum lifetime, has ended.
// Using a session keeps it alive.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	user, lastSeen, err := s.activeSession(ctx, token)
	if err != nil {
		return User{}, err
	}
	now := s.now()
	if now.Unix()-lastSeen >= int64(lastSeenWriteInterval/time.Second) {
		if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`,
			now.Unix(), hashToken(token)); err != nil {
			return User{}, err
		}
	}
	return user, nil
}

// SessionActive reports whether token still names an active session, without
// counting the check as use. A page left open can ask it repeatedly and still
// be logged out when its user goes idle.
func (s *Service) SessionActive(ctx context.Context, token string) (bool, error) {
	_, _, err := s.activeSession(ctx, token)
	if errors.Is(err, ErrUnauthenticated) {
		return false, nil
	}
	return err == nil, err
}

// ActiveUser returns the user of an active session without counting the check as use.
func (s *Service) ActiveUser(ctx context.Context, token string) (User, error) {
	user, _, err := s.activeSession(ctx, token)
	return user, err
}

// activeSession finds the user and last activity time of a session that has
// neither gone idle nor outlived its maximum lifetime.
func (s *Service) activeSession(ctx context.Context, token string) (User, int64, error) {
	idleMinutes, err := s.IdleMinutes(ctx)
	if err != nil {
		return User{}, 0, err
	}
	now := s.now()
	idleCutoff := now.Add(-time.Duration(idleMinutes) * time.Minute).Unix()
	var user User
	var lastSeen int64
	err = s.db.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.role, u.disabled, u.alliance, u.last_login_at, s.last_seen_at
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND s.expires_at > ? AND s.last_seen_at > ? AND u.disabled = 0`,
		hashToken(token), now.Unix(), idleCutoff).
		Scan(&user.ID, &user.Username, &user.Role, &user.Disabled, &user.Alliance, &user.LastLoginAt, &lastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, 0, ErrUnauthenticated
	}
	if err != nil {
		return User{}, 0, err
	}
	return user, lastSeen, nil
}

// Logout ends the session for token. Unknown tokens are not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// Audit appends an entry to the audit log.
func (s *Service) Audit(ctx context.Context, actor, action, detail, remoteAddr string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO audit_log (at, actor, action, detail, remote_addr) VALUES (?, ?, ?, ?, ?)`,
		s.now().Unix(), actor, action, detail, remoteAddr)
	return err
}

// AuditEntry is one line of the audit log.
type AuditEntry struct {
	ID         int64  `json:"id"`
	At         int64  `json:"at"`
	Actor      string `json:"actor"`
	Action     string `json:"action"`
	Detail     string `json:"detail"`
	RemoteAddr string `json:"remoteAddr"`
}

// AuditFilter narrows the audit log. Empty fields match everything; BeforeID
// pages backwards from an entry.
type AuditFilter struct {
	Actor    string
	Action   string
	BeforeID int64
	Limit    int
}

// maxAuditPage bounds one page of the audit log.
const maxAuditPage = 1000

// ListAudit returns audit entries newest first. Action matches as a prefix, so
// "match." finds every match action.
func (s *Service) ListAudit(ctx context.Context, filter AuditFilter) ([]AuditEntry, error) {
	limit := filter.Limit
	if limit <= 0 || limit > maxAuditPage {
		limit = maxAuditPage
	}
	query := `SELECT id, at, actor, action, detail, remote_addr FROM audit_log WHERE 1 = 1`
	args := []any{}
	if filter.Actor != "" {
		query += ` AND actor = ?`
		args = append(args, filter.Actor)
	}
	if filter.Action != "" {
		query += ` AND action LIKE ? ESCAPE '\'`
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(filter.Action)
		args = append(args, escaped+"%")
	}
	if filter.BeforeID > 0 {
		query += ` AND id < ?`
		args = append(args, filter.BeforeID)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []AuditEntry{}
	for rows.Next() {
		var entry AuditEntry
		if err := rows.Scan(&entry.ID, &entry.At, &entry.Actor, &entry.Action, &entry.Detail, &entry.RemoteAddr); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

// hashToken means a leaked database or backup does not expose live sessions.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken(size int) (string, error) {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}
