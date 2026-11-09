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
	RoleAdmin       Role = "admin"
	RoleFTA         Role = "fta"
	RoleHeadRef     Role = "head_ref"
	RoleScorekeeper Role = "scorekeeper"
	RoleReferee     Role = "referee"
)

// SessionLifetime covers a full event day without a mid-match logout.
const SessionLifetime = 24 * time.Hour

const (
	minPasswordBytes = 8
	maxPasswordBytes = 72 // bcrypt's input limit.
	maxUsernameBytes = 64
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthenticated    = errors.New("unauthenticated")
	ErrUsernameTaken      = errors.New("username taken")
	ErrInvalidUser        = errors.New("invalid user")
)

// User is an operator account. It never carries the password hash.
type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     Role   `json:"role"`
	Disabled bool   `json:"disabled"`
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

// Bootstrap creates the first admin when no accounts exist. It returns the
// generated password, or "" when accounts already exist.
func (s *Service) Bootstrap(ctx context.Context) (string, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return "", err
	}
	if count > 0 {
		return "", nil
	}
	password, err := randomToken(18)
	if err != nil {
		return "", err
	}
	if _, err := s.CreateUser(ctx, "admin", password, RoleAdmin); err != nil {
		return "", err
	}
	return password, nil
}

// CreateUser adds an account after validating its fields.
func (s *Service) CreateUser(ctx context.Context, username, password string, role Role) (User, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > maxUsernameBytes {
		return User{}, fmt.Errorf("%w: username must be 1-%d bytes", ErrInvalidUser, maxUsernameBytes)
	}
	if len(password) < minPasswordBytes || len(password) > maxPasswordBytes {
		return User{}, fmt.Errorf("%w: password must be %d-%d bytes", ErrInvalidUser, minPasswordBytes, maxPasswordBytes)
	}
	switch role {
	case RoleAdmin, RoleFTA, RoleScorekeeper, RoleHeadRef, RoleReferee:
	default:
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
		`SELECT id, username, role, disabled FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := []User{}
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.Username, &user.Role, &user.Disabled); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

// Login verifies credentials and opens a session, returning its secret token.
func (s *Service) Login(ctx context.Context, username, password string) (string, User, time.Time, error) {
	var user User
	var hash string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, role, disabled, password_hash FROM users WHERE username = ?`,
		strings.TrimSpace(username)).Scan(&user.ID, &user.Username, &user.Role, &user.Disabled, &hash)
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
	expires := now.Add(SessionLifetime)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return "", User{}, time.Time{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		hashToken(token), user.ID, now.Unix(), expires.Unix()); err != nil {
		return "", User{}, time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", User{}, time.Time{}, err
	}
	return token, user, expires, nil
}

// Authenticate resolves a session token to its active user.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	var user User
	err := s.db.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.role, u.disabled
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND s.expires_at > ? AND u.disabled = 0`,
		hashToken(token), s.now().Unix()).Scan(&user.ID, &user.Username, &user.Role, &user.Disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	return user, nil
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
