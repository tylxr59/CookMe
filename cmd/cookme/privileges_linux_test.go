package main

import (
	"os"
	"testing"
)

func TestDataOwner(t *testing.T) {
	dir := t.TempDir()
	// A directory owned by a regular user is adopted.
	if uid, gid, err := dataOwner(dir); err != nil || (os.Getuid() != 0 && (uid != os.Getuid() || gid != os.Getgid())) {
		t.Fatalf("owner: %d:%d %v", uid, gid, err)
	}
	t.Setenv("PUID", "99")
	t.Setenv("PGID", "100")
	if uid, gid, _ := dataOwner(dir); uid != 99 || gid != 100 {
		t.Fatalf("PUID/PGID: %d:%d", uid, gid)
	}
	t.Setenv("PGID", "")
	if uid, gid, _ := dataOwner(dir); uid != 99 || gid != 99 {
		t.Fatalf("PGID defaults to PUID: %d:%d", uid, gid)
	}
	t.Setenv("PUID", "nobody")
	if _, _, err := dataOwner(dir); err == nil {
		t.Fatal("accepted a non-numeric PUID")
	}
}
