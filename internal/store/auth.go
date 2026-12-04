package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	SessionLifetime = 180 * 24 * time.Hour
	MinPassword     = 8
	MaxPassword     = 72 // bcrypt's input limit
)

// PasswordCost is the bcrypt work factor. Tests lower it.
var PasswordCost = 12

var (
	ErrUsernameTaken = errors.New("username taken")
	ErrLastAdmin     = errors.New("last admin")
	usernamePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)
)

func secret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashSecret(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// ValidateUsername returns a user-facing problem with a username, or "".
func ValidateUsername(username string) string {
	if !usernamePattern.MatchString(username) {
		return "Usernames are 1-32 letters, digits, dots, dashes, or underscores."
	}
	return ""
}

// ValidatePassword returns a user-facing problem with a new password, or "".
func ValidatePassword(password, confirm string) string {
	switch {
	case len(password) < MinPassword:
		return "Use at least 8 characters."
	case len(password) > MaxPassword:
		return "Use at most 72 bytes."
	case password != confirm:
		return "The passwords don't match."
	}
	return ""
}

func hashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), PasswordCost)
	return string(b), err
}

// TemporaryPassword returns a random password for an admin reset.
func TemporaryPassword() string {
	b := make([]byte, 9)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

type User struct {
	ID        int64
	Username  string
	Admin     bool
	CreatedAt time.Time
}

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var created int64
	err := row.Scan(&u.ID, &u.Username, &u.Admin, &created)
	u.CreatedAt = time.Unix(created, 0)
	return u, err
}

const userColumns = "id, username, is_admin, created_at"

// HasUsers reports whether sign-in is on. A cookbook with no accounts is open.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users)").Scan(&exists)
	return exists, err
}

func (s *Store) CreateUser(ctx context.Context, username, password string, admin bool) (User, error) {
	hash, err := hashPassword(password)
	if err != nil {
		return User{}, err
	}
	res, err := s.db.ExecContext(ctx, "INSERT INTO users(username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?)",
		username, hash, admin, s.now().Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, ErrUsernameTaken
		}
		return User{}, err
	}
	id, _ := res.LastInsertId()
	return s.User(ctx, id)
}

func (s *Store) User(ctx context.Context, id int64) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE id = ?", id))
}

func (s *Store) UserByName(ctx context.Context, username string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE username = ?", username))
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// dummyHash keeps sign-in timing the same whether or not a username exists.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not a real password"), bcrypt.MinCost)

// Authenticate returns the user whose username and password match.
func (s *Store) Authenticate(ctx context.Context, username, password string) (User, bool, error) {
	var hash string
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT id, password_hash FROM users WHERE username = ?", username).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return User{}, false, nil
	}
	u, err := s.User(ctx, id)
	return u, err == nil, err
}

// SetPassword changes a user's password and signs out all their sessions.
func (s *Store) SetPassword(ctx context.Context, userID int64, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE users SET password_hash = ? WHERE id = ?", hash, userID); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", userID)
	return err
}

// adminCount runs inside tx so the last-admin check and the change agree.
func adminCount(ctx context.Context, tx *sql.Tx) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE is_admin = 1").Scan(&n)
	return n, err
}

// SetAdmin promotes or demotes a user. The last admin can't be demoted.
func (s *Store) SetAdmin(ctx context.Context, userID int64, admin bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE users SET is_admin = ? WHERE id = ?", admin, userID); err != nil {
		return err
	}
	if n, err := adminCount(ctx, tx); err != nil {
		return err
	} else if n == 0 {
		return ErrLastAdmin
	}
	return tx.Commit()
}

// DeleteUser removes a user with their sessions. The last admin
// can't be removed this way; DeleteAllUsers turns sign-in off instead.
func (s *Store) DeleteUser(ctx context.Context, userID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id = ?", userID); err != nil {
		return err
	}
	var remaining int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&remaining); err != nil {
		return err
	}
	admins, err := adminCount(ctx, tx)
	if err != nil {
		return err
	}
	if remaining == 0 || admins == 0 {
		return ErrLastAdmin
	}
	return tx.Commit()
}

// DeleteAllUsers turns sign-in off: every account and session is removed and
// anyone with the link can browse and edit the cookbook.
func (s *Store) DeleteAllUsers(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM users")
	return err
}

// CreateSession returns a new session secret for a browser cookie.
func (s *Store) CreateSession(ctx context.Context, userID int64) (string, time.Time, error) {
	token := secret()
	now := s.now()
	expires := now.Add(SessionLifetime)
	_, err := s.db.ExecContext(ctx, "INSERT INTO sessions(token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)",
		hashSecret(token), userID, now.Unix(), expires.Unix())
	return token, expires, err
}

// SessionUser returns the user signed in with a session secret.
func (s *Store) SessionUser(ctx context.Context, token string) (User, bool, error) {
	if token == "" {
		return User{}, false, nil
	}
	u, err := scanUser(s.db.QueryRowContext(ctx,
		"SELECT u.id, u.username, u.is_admin, u.created_at FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > ?",
		hashSecret(token), s.now().Unix()))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false, nil
	}
	return u, err == nil, err
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", hashSecret(token))
	return err
}
