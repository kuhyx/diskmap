package trash

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func setup(t *testing.T) (home, work string) {
	t.Helper()
	base := t.TempDir()
	home = filepath.Join(base, "data")
	work = filepath.Join(base, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", home)
	return home, work
}

func TestTrashMovesFileAndWritesInfo(t *testing.T) {
	home, work := setup(t)
	f := filepath.Join(work, "a b%.txt")
	if err := os.WriteFile(f, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Trash(f); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(f); !os.IsNotExist(err) {
		t.Fatal("source still exists")
	}
	if b, err := os.ReadFile(filepath.Join(home, "Trash", "files", "a b%.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("trashed file: %q %v", b, err)
	}
	info, err := os.ReadFile(filepath.Join(home, "Trash", "info", "a b%.txt.trashinfo"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(info)
	if !strings.HasPrefix(s, "[Trash Info]\nPath=") || !strings.Contains(s, "a%20b%25.txt") || !strings.Contains(s, "DeletionDate=") {
		t.Fatalf("bad trashinfo:\n%s", s)
	}
}

func TestTrashNameCollision(t *testing.T) {
	home, work := setup(t)
	for i := 0; i < 2; i++ {
		d := filepath.Join(work, "dir")
		if err := os.MkdirAll(filepath.Join(d, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := Trash(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"dir", "dir.2"} {
		if _, err := os.Stat(filepath.Join(home, "Trash", "files", n, "sub")); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
}

func TestTrashDoesNotFollowSymlink(t *testing.T) {
	home, work := setup(t)
	target := filepath.Join(work, "target")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Trash(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal("symlink target was moved")
	}
	if fi, err := os.Lstat(filepath.Join(home, "Trash", "files", "link")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("link not trashed as a link")
	}
}

func TestTrashErrorLeavesNoInfo(t *testing.T) {
	home, work := setup(t)
	locked := filepath.Join(work, "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(locked, "f")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if err := Trash(f); err == nil {
		t.Fatal("expected error for file in read-only dir")
	}
	if ents, _ := os.ReadDir(filepath.Join(home, "Trash", "info")); len(ents) != 0 {
		t.Fatalf("stale trashinfo left: %v", ents)
	}
}

func TestDeleteRemovesTree(t *testing.T) {
	_, work := setup(t)
	d, outside := filepath.Join(work, "d"), filepath.Join(work, "outside")
	want := int64(1) // d itself
	for i := range 30 {
		sub := filepath.Join(d, strconv.Itoa(i%3), strconv.Itoa(i))
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := range 20 {
			if err := os.WriteFile(filepath.Join(sub, strconv.Itoa(j)), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want += 21
	}
	want += 3
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "keep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(d, "link")); err != nil {
		t.Fatal(err)
	}
	want++
	var removed atomic.Int64
	if err := Delete(d, &removed); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(d); !os.IsNotExist(err) {
		t.Fatal("still exists")
	}
	if removed.Load() != want {
		t.Fatalf("counted %d entries, want %d", removed.Load(), want)
	}
	if _, err := os.Stat(filepath.Join(outside, "keep")); err != nil {
		t.Fatal("followed a symlink out of the tree")
	}
	if err := Delete(d, &removed); !os.IsNotExist(err) {
		t.Fatalf("missing path: %v", err)
	}
}

func TestDeleteSingleFileAndLink(t *testing.T) {
	_, work := setup(t)
	f, link := filepath.Join(work, "f"), filepath.Join(work, "l")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f, link); err != nil {
		t.Fatal(err)
	}
	var removed atomic.Int64
	if err := Delete(link, &removed); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatal("link target removed")
	}
	if err := Delete(f, &removed); err != nil || removed.Load() != 2 {
		t.Fatalf("%v, counted %d", err, removed.Load())
	}
}

// What cannot be removed stays, the rest still goes, and the error says why.
func TestDeletePartialFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	_, work := setup(t)
	d := filepath.Join(work, "d")
	locked, free, empty := filepath.Join(d, "locked"), filepath.Join(d, "free"), filepath.Join(d, "empty")
	for _, p := range []string{locked, free, empty} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(locked, "f"), filepath.Join(free, "f")} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(empty, 0); err != nil { // unreadable but empty: it can go
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	var removed atomic.Int64
	if err := Delete(d, &removed); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("want permission denied, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(locked, "f")); err != nil {
		t.Fatal("locked file is gone")
	}
	for _, p := range []string{free, empty} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still exists", p)
		}
	}
	if removed.Load() != 3 {
		t.Fatalf("counted %d, want 3", removed.Load())
	}
}
