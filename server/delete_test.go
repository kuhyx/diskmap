package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/kuhyx/diskmap/scan"
)

// A delete slower than the grace answers in time with its progress; a
// dismissed root prompt leaves the path in the tree.
func TestSlowDeleteReportsProgress(t *testing.T) {
	s, root := newServer(t)
	victim := filepath.Join(root, "a")
	release := make(chan struct{})
	s.elevate = func(string) error { <-release; return errCancelled }
	b, _ := json.Marshal(map[string]any{"paths": []string{victim}, "permanent": true, "elevate": true})
	start := time.Now()
	j := call(t, s, "POST", "/api/delete", string(b))
	if d := time.Since(start); d > time.Second {
		t.Fatalf("answer took %v while the delete was still running", d)
	}
	if j.Done || j.Total != 3 || j.Results != nil {
		t.Fatalf("running job: %+v", j)
	}
	url := "/api/job?id=" + strconv.FormatInt(j.ID, 10)
	if j = call(t, s, "GET", url, ""); j.Done {
		t.Fatalf("still running: %+v", j)
	}
	close(release)
	for !j.Done {
		j = call(t, s, "GET", url, "")
	}
	if len(j.Results) != 1 || !j.Results[0].Cancelled || s.tree().Lookup(victim) == nil {
		t.Fatalf("cancelled: %+v", j)
	}
	if rec := do(s, "GET", "/api/job?id=999", "", map[string]string{"X-Token": tok}); rec.Code != 404 {
		t.Fatalf("unknown job: %d", rec.Code)
	}
}

// startDelete takes paths out of the tree before it returns, so the list the
// UI asks for next is right even while the disk is still busy.
func TestDeleteLeavesTreeAtOnce(t *testing.T) {
	s, root := newServer(t)
	victim := filepath.Join(root, "a")
	j := s.startDelete(s.tree(), []string{victim, filepath.Join(victim, "f1")}, true, false)
	if s.tree().Lookup(victim) != nil {
		t.Fatal("still in the tree")
	}
	<-j.done
	if !j.results[0].OK || j.results[1].Error != notScanned || j.removed.Load() != 3 {
		t.Fatalf("%+v removed=%d", j.results, j.removed.Load())
	}
	if _, err := os.Lstat(victim); !os.IsNotExist(err) {
		t.Fatal("still on disk")
	}
}

// A wipe that only partly works puts the rest back with its real size.
func TestPartialWipeReturnsToTree(t *testing.T) {
	s, root := lockedServer(t)
	if err := os.WriteFile(filepath.Join(root, "a", "f1"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(root, "ro")
	before := *s.tree().Lookup(locked)
	extra := filepath.Join(locked, "victim")
	if err := os.Chmod(locked, 0o755); err != nil { // now only victim/f is stuck
		t.Fatal(err)
	}
	res := deleteReq(t, s, []string{locked}, true)
	if res[0].OK || res[0].Error != "permission denied" {
		t.Fatalf("%+v", res)
	}
	got := s.tree().Lookup(locked)
	if got == nil || got.Count != before.Count || s.tree().Lookup(filepath.Join(extra, "f")) == nil {
		t.Fatalf("back in the tree as %+v, was %+v", got, before)
	}
}

func totals(t *testing.T, s *Server) scan.Progress {
	t.Helper()
	var out struct{ Progress scan.Progress }
	rec := do(s, "GET", "/api/progress", "", map[string]string{"X-Token": tok})
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Progress
}

// The header's files and bytes follow each delete, also one that stops midway.
func TestProgressFollowsDeletes(t *testing.T) {
	s, root := lockedServer(t)
	check := func(step string, files int64) {
		t.Helper()
		want := s.tree().Lookup(root).Size
		if p := totals(t, s); !p.Done || p.Files != files || p.Bytes != want {
			t.Fatalf("%s: %+v, want %d files, %d bytes", step, p, files, want)
		}
	}
	start := totals(t, s)
	check("scan", start.Files)
	if res := deleteReq(t, s, []string{filepath.Join(root, "a")}, true); !res[0].OK {
		t.Fatalf("%+v", res)
	}
	check("folder of 2 files", start.Files-2)
	if err := os.Chmod(filepath.Join(root, "ro"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ro", "new"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if res := deleteReq(t, s, []string{filepath.Join(root, "ro")}, true); res[0].OK {
		t.Fatalf("%+v", res)
	}
	check("partial wipe", start.Files-2)
}
