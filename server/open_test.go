package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kuhyx/diskmap/scan"
)

func openReq(t *testing.T, s *Server, path string) Result {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"path": path})
	rec := do(s, "POST", "/api/open", string(b), map[string]string{"X-Token": tok})
	var res Result
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	return res
}

func TestOpenTakesOnlyScannedPaths(t *testing.T) {
	s, root := newServer(t)
	var opened []string
	s.open = func(p string) error { opened = append(opened, p); return nil }
	file, gone := filepath.Join(root, "keep"), filepath.Join(root, "b", "g")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", "/etc/passwd", filepath.Join(root, "nope"), gone} {
		if res := openReq(t, s, p); res.OK || res.Error == "" {
			t.Errorf("%q: %+v", p, res)
		}
	}
	for _, p := range []string{root, file} {
		if res := openReq(t, s, p); !res.OK {
			t.Errorf("%q: %+v", p, res)
		}
	}
	if len(opened) != 2 || opened[0] != root || opened[1] != file {
		t.Fatalf("opened %q", opened)
	}
	s.open = func(string) error { return errors.New("no app") }
	if res := openReq(t, s, file); res.OK || res.Error != "no app" {
		t.Fatalf("%+v", res)
	}
	if rec := do(s, "POST", "/api/open", `{"path":"`+file+`"}`, nil); rec.Code != 403 {
		t.Fatalf("without token: %d", rec.Code)
	}
}

func TestOpenWithReportsOnlyFastFailures(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "opener")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n[ \"$1\" = bad ] && exit 3\nexec sleep 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if openWith(bin, "bad", 10*time.Second) == nil {
		t.Error("a failed opener must be reported")
	}
	if err := openWith(bin, "stays", 50*time.Millisecond); err != nil {
		t.Error("an app that keeps running has opened:", err)
	}
}

func TestMapGoesDownToFilesAndNamesChains(t *testing.T) {
	s, root := newServer(t)
	deep := filepath.Join(root, "c", "d", "e")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "big"), make([]byte, 4<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	s = New(scan.Options{Roots: []string{root}}, tok, s.web) // scan again
	s.Wait()
	rec := do(s, "GET", "/api/tree?parts=100&path="+root, "", map[string]string{"X-Token": tok})
	var n Node
	if err := json.Unmarshal(rec.Body.Bytes(), &n); err != nil {
		t.Fatal(err)
	}
	if len(n.Kids) != 1 || n.More != 3 || n.MoreSize == 0 {
		t.Fatalf("small items are not folded: %d kids, %d more", len(n.Kids), n.More)
	}
	c := n.Kids[0]
	if c.End == nil || c.End.Path != deep || c.End.Size > c.Size || c.End.Size < 4<<20 {
		t.Fatalf("chain end %+v", c.End)
	}
	if f := c.Kids[0].Kids[0].Kids[0]; f.Path != filepath.Join(deep, "big") || f.IsDir || f.End != nil {
		t.Fatalf("map does not reach the file: %+v", f)
	}
}
