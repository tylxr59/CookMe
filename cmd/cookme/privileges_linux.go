package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// defaultID is the distroless "nonroot" user, used when nothing else says
// who should own the data.
const defaultID = 65532

// dropPrivileges runs Grubmoire as the owner of its data directory when the
// container starts as root. That makes bind mounts work without setup: on
// Unraid, /mnt/user/appdata/cookme belongs to nobody:users (99:100), so
// Grubmoire runs as 99:100. A directory owned by root, which Docker creates for
// a new bind mount, is handed to the nonroot user. PUID and PGID override
// both. The command-line tools go through this too, so `docker exec` can't
// leave root-owned database files behind.
func dropPrivileges(dataDir string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dataDir, err)
	}
	uid, gid, err := dataOwner(dataDir)
	if err != nil {
		return err
	}
	if uid == 0 {
		return nil // explicitly asked to run as root
	}
	// Hand Grubmoire's own files to that user: the directory and the database
	// with its WAL files. The recipe and photo folders are handed over too
	// when someone else owns them, which happens when they're copied into a
	// volume with `docker cp`, so Grubmoire can save into them. The files inside
	// can stay as they are: saving replaces a file rather than writing to
	// it. Anything else in the directory is left alone.
	paths := []string{dataDir}
	matches, _ := filepath.Glob(filepath.Join(dataDir, "cookme.db*"))
	paths = append(paths, matches...)
	for _, sub := range []string{"recipes", "images"} {
		p := filepath.Join(dataDir, sub)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			if st, ok := info.Sys().(*syscall.Stat_t); ok && (int(st.Uid) != uid || int(st.Gid) != gid) {
				paths = append(paths, p)
			}
		}
	}
	for _, p := range paths {
		if err := os.Lchown(p, uid, gid); err != nil {
			return fmt.Errorf("give %s to %d:%d: %w", p, uid, gid, err)
		}
	}
	if err := syscall.Setgroups(nil); err != nil {
		return fmt.Errorf("drop groups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("switch to group %d: %w", gid, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("switch to user %d: %w", uid, err)
	}
	return nil
}

func dataOwner(dataDir string) (int, int, error) {
	if puid := os.Getenv("PUID"); puid != "" {
		uid, err := strconv.Atoi(puid)
		if err != nil || uid < 0 {
			return 0, 0, fmt.Errorf("PUID must be a number, got %q", puid)
		}
		gid := uid
		if pgid := os.Getenv("PGID"); pgid != "" {
			if gid, err = strconv.Atoi(pgid); err != nil || gid < 0 {
				return 0, 0, fmt.Errorf("PGID must be a number, got %q", pgid)
			}
		}
		return uid, gid, nil
	}
	info, err := os.Stat(dataDir)
	if err != nil {
		return 0, 0, err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid != 0 {
		return int(st.Uid), int(st.Gid), nil
	}
	return defaultID, defaultID, nil
}
