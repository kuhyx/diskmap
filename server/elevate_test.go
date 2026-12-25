package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuhyx/diskmap/scan"
)

type eresult struct {
	Path      string `json:"path"`
	OK        bool   `json:"ok"`
	Error     string `json:"error"`
	NeedsRoot bool   `json:"needs_root"`
	Owned     bool   `json:"owned"`
	Cancelled bool   `json:"cancelled"`
}

func post(t *testing.T, s *Server, body map[string]any) []eresult {
	t.Helper()
	var out []eresult
	runDelete(t, s, body, &out)
	return out
}

// fakePkexec writes a pkexec stand-in that adds a line to dir/prompts and then
// exits with code. Code 0 runs the command with an rm that logs its argv to
// dir/argv and, like root, gets past a read-only folder (locked again after).
func fakePkexec(t *testing.T, code int) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(dir, "pkexec")
	script := "#!/bin/sh\necho prompt >> " + dir + "/prompts\n"
	switch code {
	case 0:
		script += "exec \"$1\" \"$2\" \"$(printf %s \"$3\" | sed 's#/usr/bin/rm#" + dir + "/rm#')\"\n"
	case 127:
		script += "echo 'Error executing command as another user: No authentication agent found.' >&2\nexit 127\n"
	default:
		script += "exit 126\n"
	}
	rm := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + dir + "/argv\n" + `for a; do last=$a; done
d="$(dirname "$last")"
[ -w "$d" ] || locked=1
chmod -R u+w "$d"
/usr/bin/rm "$@"
code=$?
[ -z "$locked" ] || chmod u-w "$d"
exit $code
`
	for p, body := range map[string]string{bin: script, filepath.Join(dir, "rm"): rm} {
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin, dir
}

func prompts(t *testing.T, dir string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "prompts"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

// lockedServer scans a tree with a read-only dir "ro" (a fake root-owned
// folder: the user cannot remove what is inside it).
func lockedServer(t *testing.T) (*Server, string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	s, root := newServer(t)
	ro := filepath.Join(root, "ro")
	if err := os.MkdirAll(filepath.Join(ro, "victim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ro, "victim", "f"), make([]byte, 20000), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Join(ro, "victim"), ro} {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755); _ = os.Chmod(filepath.Join(ro, "victim"), 0o755) })
	s2 := New(scan.Options{Roots: []string{root}}, tok, s.web)
	s2.Wait()
	s2.owner = func(string) bool { return false }
	return s2, root
}

func TestPermissionDeniedNeedsRoot(t *testing.T) {
	s, root := lockedServer(t)
	victim := filepath.Join(root, "ro", "victim")
	for _, perm := range []bool{false, true} {
		res := post(t, s, map[string]any{"paths": []string{victim}, "permanent": perm})
		if len(res) != 1 || res[0].OK || !res[0].NeedsRoot || res[0].Owned {
			t.Fatalf("permanent=%v: %+v", perm, res)
		}
	}
	if _, err := os.Stat(filepath.Join(victim, "f")); err != nil {
		t.Fatal("victim touched without elevation")
	}
}

func TestOwnedFlag(t *testing.T) {
	s, root := lockedServer(t)
	victim := filepath.Join(root, "ro", "victim")
	var asked string
	s.owner = func(p string) bool { asked = p; return true }
	res := post(t, s, map[string]any{"paths": []string{victim}})
	if !res[0].NeedsRoot || !res[0].Owned || asked != victim {
		t.Fatalf("%+v asked=%q", res, asked)
	}
}

func TestElevatedDeleteRunsRm(t *testing.T) {
	s, root := lockedServer(t)
	bin, dir := fakePkexec(t, 0)
	s.elevate = pkexecElevator(bin)
	victim := filepath.Join(root, "ro", "victim")
	before := s.tree().Lookup(root).Size
	res := post(t, s, map[string]any{"paths": []string{victim}, "permanent": true, "elevate": true})
	if len(res) != 1 || !res[0].OK {
		t.Fatalf("%+v", res)
	}
	argv, _ := os.ReadFile(filepath.Join(dir, "argv"))
	want := "-rf\n--one-file-system\n--\n" + victim + "\n"
	if string(argv) != want {
		t.Fatalf("rm argv %q, want %q", argv, want)
	}
	if _, err := os.Lstat(victim); !os.IsNotExist(err) {
		t.Fatal("victim still there")
	}
	if s.tree().Lookup(victim) != nil || s.tree().Lookup(root).Size >= before {
		t.Fatal("tree not updated")
	}
}

// One prompt covers every later root delete, in the same request or not, and
// odd names reach rm unchanged.
func TestElevatedAsksOnce(t *testing.T) {
	_, root := lockedServer(t)
	ro := filepath.Join(root, "ro")
	names := []string{"plain", "two words", "new\nline\n", "-rf", `q'"$(x)\`, "bad\xffbyte", " edge "}
	if err := os.Chmod(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, n := range names {
		p := filepath.Join(ro, n)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	bin, dir := fakePkexec(t, 0)
	remove := pkexecElevator(bin)
	for _, p := range paths {
		if err := remove(p); err != nil {
			t.Fatalf("%q: %v", p, err)
		}
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("%q still there", p)
		}
	}
	if _, err := os.Stat(filepath.Join(ro, "victim", "f")); err != nil {
		t.Fatal("a file nobody picked is gone")
	}
	if n := prompts(t, dir); n != 1 {
		t.Fatalf("%d prompts for %d paths", n, len(paths))
	}
}

// A failed rm reports its message and keeps the root helper; a helper that
// died is started again by the next delete.
func TestRootHelperSurvivesFailure(t *testing.T) {
	bin, dir := fakePkexec(t, 0)
	h := &rootHelper{bin: bin}
	// rm refuses any path that ends in "/.".
	if err := h.remove(t.TempDir() + "/."); err == nil || !strings.Contains(err.Error(), "refusing to remove") {
		t.Fatalf("rm error lost: %v", err)
	}
	free := filepath.Join(t.TempDir(), "f")
	if err := h.remove(free); err != nil || prompts(t, dir) != 1 {
		t.Fatalf("after a failure: %v, %d prompts", err, prompts(t, dir))
	}
	h.conn.Close()
	if err := h.remove(free); err == nil {
		t.Fatal("dead helper not reported")
	}
	if err := h.remove(free); err != nil || prompts(t, dir) != 2 {
		t.Fatalf("restart: %v, %d prompts", err, prompts(t, dir))
	}
}

// Saying no once is the answer for every path of the request.
func TestElevatedRefusalAsksOnce(t *testing.T) {
	s, root := lockedServer(t)
	victim := filepath.Join(root, "ro", "victim")
	paths := []string{victim, filepath.Join(victim, "f")}
	for _, code := range []int{126, 127} {
		bin, dir := fakePkexec(t, code)
		s.elevate = pkexecElevator(bin)
		res := post(t, s, map[string]any{"paths": paths, "permanent": true, "elevate": true})
		for _, r := range res {
			if r.OK || r.Cancelled != (code == 126) || (r.Error == "") != (code == 126) {
				t.Fatalf("exit %d: %+v", code, res)
			}
		}
		if n := prompts(t, dir); n != 1 {
			t.Fatalf("exit %d: %d prompts for one request", code, n)
		}
	}
}

func TestElevateNeedsPermanent(t *testing.T) {
	s, root := lockedServer(t)
	called := false
	s.elevate = func(string) error { called = true; return nil }
	res := post(t, s, map[string]any{"paths": []string{filepath.Join(root, "ro", "victim")}, "elevate": true})
	if res[0].OK || called {
		t.Fatalf("elevated trash allowed: %+v", res)
	}
}

func TestElevatedCancelAndNoAgent(t *testing.T) {
	s, root := lockedServer(t)
	victim := filepath.Join(root, "ro", "victim")
	bin, _ := fakePkexec(t, 126)
	s.elevate = pkexecElevator(bin)
	res := post(t, s, map[string]any{"paths": []string{victim}, "permanent": true, "elevate": true})
	if res[0].OK || !res[0].Cancelled || res[0].Error != "" {
		t.Fatalf("cancel: %+v", res)
	}
	bin, _ = fakePkexec(t, 127)
	s.elevate = pkexecElevator(bin)
	res = post(t, s, map[string]any{"paths": []string{victim}, "permanent": true, "elevate": true})
	if res[0].OK || res[0].Cancelled || !strings.Contains(res[0].Error, "No authentication agent") {
		t.Fatalf("no agent: %+v", res)
	}
	s.elevate = pkexecElevator(filepath.Join(t.TempDir(), "missing-pkexec"))
	res = post(t, s, map[string]any{"paths": []string{victim}, "permanent": true, "elevate": true})
	if res[0].OK || res[0].Error == "" {
		t.Fatalf("missing pkexec: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(victim, "f")); err != nil {
		t.Fatal("victim removed")
	}
}

func TestElevatedSymlinkDeletesLinkOnly(t *testing.T) {
	s, root := newServer(t)
	if os.Geteuid() == 0 {
		t.Skip("root")
	}
	target := filepath.Join(root, "b")
	link := filepath.Join(root, "ln")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	s2 := New(scan.Options{Roots: []string{root}}, tok, s.web)
	s2.Wait()
	bin, dir := fakePkexec(t, 0)
	s2.elevate = pkexecElevator(bin)
	res := post(t, s2, map[string]any{"paths": []string{link}, "permanent": true, "elevate": true})
	if !res[0].OK {
		t.Fatalf("%+v", res)
	}
	argv, _ := os.ReadFile(filepath.Join(dir, "argv"))
	if !strings.HasSuffix(string(argv), "\n"+link+"\n") {
		t.Fatalf("argv %q", argv)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatal("link still there")
	}
	if _, err := os.Stat(filepath.Join(target, "g")); err != nil {
		t.Fatal("symlink target damaged")
	}
}

func TestProtectedPaths(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, p := range []string{"/", "/usr", "/etc", "/home", "/tmp", "/root", "/sys", home, "/usr/", "/usr/../usr"} {
		if !isProtected(filepath.Clean(p)) {
			t.Errorf("%s not protected", p)
		}
	}
	for _, p := range []string{"/usr/share/dm-test", "/tmp/x", "/etc/foo", filepath.Join(home, "x")} {
		if isProtected(p) {
			t.Errorf("%s protected", p)
		}
	}
}

// The protected list is re-checked on the path after its parent is resolved.
func TestResolveRechecksProtected(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/", filepath.Join(dir, "slash")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveElevated(filepath.Join(dir, "slash", "usr")); err == nil {
		t.Fatal("resolved /usr not refused")
	}
	got, err := resolveElevated(filepath.Join(dir, "slash"))
	if err != nil || got != filepath.Join(dir, "slash") {
		t.Fatalf("link itself: %q %v", got, err)
	}
}

func TestProtectedRefusedForTrash(t *testing.T) {
	s, _ := newServer(t)
	home, _ := os.UserHomeDir()
	res := post(t, s, map[string]any{"paths": []string{"/tmp", home}})
	for _, r := range res {
		if r.OK || r.Error == "" {
			t.Fatalf("%+v", r)
		}
	}
}

// A protected path inside the scan (here: $HOME) is refused for trash and
// permanent delete alike, while its children stay deletable.
func TestProtectedRefusedInsideScan(t *testing.T) {
	s, root := newServer(t)
	home := filepath.Join(root, "a")
	t.Setenv("HOME", home)
	for _, perm := range []bool{false, true} {
		res := post(t, s, map[string]any{"paths": []string{home}, "permanent": perm})
		if res[0].OK || res[0].Error != "refusing to delete a protected path" {
			t.Fatalf("permanent=%v: %+v", perm, res)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "f1")); err != nil {
		t.Fatal("protected dir touched")
	}
	res := post(t, s, map[string]any{"paths": []string{filepath.Join(home, "f1")}, "permanent": true})
	if !res[0].OK {
		t.Fatalf("child refused: %+v", res)
	}
}
