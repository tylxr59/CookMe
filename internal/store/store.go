// Package store owns Grubmoire's SQLite database: instance settings, accounts,
// and browser sessions. Recipes themselves are Markdown files; see package
// recipes.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Settings keys.
const (
	SettingSiteName      = "site_name"
	SettingSetupComplete = "setup_complete"
	// SettingPrivate is "1" when visitors must sign in to see recipes. It
	// only matters while sign-in is on.
	SettingPrivate    = "private"
	SettingTheme      = "theme"
	SettingGetmeURL   = "getme_url"
	SettingGetmeToken = "getme_token"
)

// Store wraps one SQLite connection. Grubmoire is one process with little data
// here, so a single connection serializes every transaction.
type Store struct {
	db  *sql.DB
	now func() time.Time
	// sessionUser runs on every signed-in request, so SQLite parses it once.
	sessionUser *sql.Stmt

	// Every request needs the settings and whether sign-in is on, so they're
	// kept in memory. Only this process changes them (the CLI's
	// reset-password touches passwords and sessions, which aren't cached);
	// each write below calls invalidate.
	mu   sync.Mutex
	gen  uint64
	snap *Snapshot
}

// Snapshot is what every request needs to know about the instance.
type Snapshot struct {
	// Settings is shared between callers: don't change it.
	Settings map[string]string
	HasUsers bool
}

// Snapshot returns the settings and whether any account exists, from memory
// when nothing has changed since they were last read.
func (s *Store) Snapshot(ctx context.Context) (Snapshot, error) {
	s.mu.Lock()
	if s.snap != nil {
		snap := *s.snap
		s.mu.Unlock()
		return snap, nil
	}
	gen := s.gen
	s.mu.Unlock()
	settings, err := s.Settings(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	hasUsers, err := s.HasUsers(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	snap := Snapshot{Settings: settings, HasUsers: hasUsers}
	s.mu.Lock()
	// A write that landed while reading would make this stale.
	if s.gen == gen {
		s.snap = &snap
	}
	s.mu.Unlock()
	return snap, nil
}

// invalidate drops the cached Snapshot after a write to settings or users.
func (s *Store) invalidate() {
	s.mu.Lock()
	s.gen++
	s.snap = nil
	s.mu.Unlock()
}

// Open opens (creating if needed) the database at path and applies migrations.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	s.sessionUser, err = db.Prepare("SELECT u.id, u.username, u.is_admin, u.created_at FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > ?")
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.sessionUser.Close()
	return s.db.Close()
}

// Ping reports whether the database answers queries.
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

var migrations = []string{
	// 1: settings, accounts, and browser sessions.
	`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL UNIQUE COLLATE NOCASE,
		password_hash TEXT NOT NULL,
		is_admin INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE sessions (
		token_hash TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL
	);
	CREATE INDEX idx_sessions_user ON sessions(user_id);`,
}

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("database schema %d is newer than this Grubmoire (%d); upgrade Grubmoire", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
		return err
	}
	return tx.Commit()
}

// Prune removes expired sessions.
func (s *Store) Prune(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at < ?", s.now().Unix())
	return err
}

// Setting returns a stored setting, or "" when unset.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

// Settings returns every stored setting.
func (s *Store) Settings(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT key, value FROM settings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSetting stores a setting. An empty value deletes it.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	defer s.invalidate()
	if value == "" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", key)
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	return err
}
