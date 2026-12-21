package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var ctx = context.Background()

func open(t *testing.T) *Store {
	t.Helper()
	PasswordCost = bcrypt.MinCost
	s, err := Open(filepath.Join(t.TempDir(), "cookme.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSettings(t *testing.T) {
	s := open(t)
	if v, err := s.Setting(ctx, SettingSiteName); v != "" || err != nil {
		t.Fatalf("unset: %q %v", v, err)
	}
	s.SetSetting(ctx, SettingSiteName, "Kitchen")
	s.SetSetting(ctx, SettingSiteName, "Our Kitchen")
	s.SetSetting(ctx, SettingTheme, "basil")
	s.SetSetting(ctx, SettingTheme, "")
	all, err := s.Settings(ctx)
	if err != nil || len(all) != 1 || all[SettingSiteName] != "Our Kitchen" {
		t.Fatalf("settings: %v %v", all, err)
	}
}

func TestUsersAndSessions(t *testing.T) {
	s := open(t)
	if on, _ := s.HasUsers(ctx); on {
		t.Fatal("new database has users")
	}
	alice, err := s.CreateUser(ctx, "alice", "correcthorse", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(ctx, "ALICE", "correcthorse", false); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate username: %v", err)
	}
	bob, _ := s.CreateUser(ctx, "bob", "battery-staple", false)

	if _, ok, _ := s.Authenticate(ctx, "alice", "wrong"); ok {
		t.Fatal("wrong password accepted")
	}
	if u, ok, _ := s.Authenticate(ctx, "Alice", "correcthorse"); !ok || u.ID != alice.ID {
		t.Fatal("sign-in failed")
	}

	token, _, err := s.CreateSession(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if u, ok, _ := s.SessionUser(ctx, token); !ok || u.Username != "bob" {
		t.Fatal("session not found")
	}
	// A new password signs out every session.
	s.SetPassword(ctx, bob.ID, "new-password")
	if _, ok, _ := s.SessionUser(ctx, token); ok {
		t.Fatal("session survived a password change")
	}

	// Expired sessions don't count and get pruned.
	token, _, _ = s.CreateSession(ctx, bob.ID)
	s.now = func() time.Time { return time.Now().Add(SessionLifetime + time.Hour) }
	if _, ok, _ := s.SessionUser(ctx, token); ok {
		t.Fatal("expired session accepted")
	}
	if err := s.Prune(ctx); err != nil {
		t.Fatal(err)
	}

	// The last admin stays.
	if err := s.SetAdmin(ctx, alice.ID, false); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demoted the last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, alice.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("removed the last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAllUsers(ctx); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.HasUsers(ctx); on {
		t.Fatal("sign-in still on")
	}
}

func TestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookme.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.SetSetting(ctx, SettingSetupComplete, "1")
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, _ := s.Setting(ctx, SettingSetupComplete); v != "1" {
		t.Fatal("setting lost on reopen")
	}
}

func TestSnapshotFollowsWrites(t *testing.T) {
	s := open(t)
	check := func(name string, users bool) {
		t.Helper()
		snap, err := s.Snapshot(ctx)
		if err != nil || snap.Settings[SettingSiteName] != name || snap.HasUsers != users {
			t.Fatalf("snapshot: %v %v, want %q %v", snap, err, name, users)
		}
	}
	check("", false)
	s.SetSetting(ctx, SettingSiteName, "Kitchen")
	check("Kitchen", false)
	alice, err := s.CreateUser(ctx, "alice", "correcthorse", true)
	if err != nil {
		t.Fatal(err)
	}
	check("Kitchen", true)
	bob, _ := s.CreateUser(ctx, "bob", "correcthorse", false)
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	check("Kitchen", true)
	s.DeleteAllUsers(ctx)
	check("Kitchen", false)
	s.SetSetting(ctx, SettingSiteName, "")
	check("", false)
	_ = alice
}
