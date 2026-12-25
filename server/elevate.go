package server

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
)

// noRoot means root access was not given (as opposed to a delete that failed
// as root): the rest of the request must not ask for the password again.
type noRoot struct{ error }

func (e noRoot) Unwrap() error { return e.error }

// errCancelled means the user dismissed the polkit prompt.
var errCancelled error = noRoot{errors.New("cancelled")}

// rootLoop is all that runs as root. It reads NUL-ended paths, deletes each
// one and answers with rm's exit code and message, both NUL-ended. It ends
// when diskmap does, because its stdin then closes.
const rootLoop = `export LC_ALL=C
printf 'ready\0'
while IFS= read -r -d '' path; do
  msg="$(/usr/bin/rm -rf --one-file-system -- "$path" 2>&1 </dev/null)"
  printf '%s\0%s\0' "$?" "$msg"
done`

// rootHelper keeps one rootLoop running, so polkit asks for the password once
// per diskmap run and not once per path. The password never reaches diskmap.
type rootHelper struct {
	bin  string
	mu   sync.Mutex
	conn *os.File // nil until the user has given root access
	out  *bufio.Reader
}

// pkexecElevator returns an elevator that deletes paths as root through a
// rootLoop started by bin (pkexec) on the first call.
func pkexecElevator(bin string) func(string) error {
	return (&rootHelper{bin: bin}).remove
}

func (h *rootHelper) remove(path string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conn == nil {
		if err := h.start(); err != nil {
			return err
		}
	}
	_, werr := h.conn.WriteString(path + "\x00")
	code, cerr := h.out.ReadString(0)
	msg, merr := h.out.ReadString(0)
	if errors.Join(werr, cerr, merr) != nil {
		h.conn.Close()
		h.conn = nil // the next delete asks again
		return errors.New("the root helper stopped")
	}
	if code == "0\x00" {
		return nil
	}
	if msg = strings.TrimSpace(strings.TrimSuffix(msg, "\x00")); msg != "" {
		return errors.New(msg)
	}
	return errors.New("rm failed: exit " + strings.TrimSuffix(code, "\x00"))
}

// start asks for root access and waits until the loop runs. pkexec exits 126
// when the user dismisses the dialog and 127 when it is not authorised or
// cannot authenticate (e.g. no agent); only 126 is silent.
func (h *rootHelper) start() error {
	// A socket, not a pipe: another process of this user could open a pipe
	// through /proc/<pid>/fd and feed paths to the root loop.
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return noRoot{err}
	}
	ours, theirs := os.NewFile(uintptr(fds[0]), "root-helper"), os.NewFile(uintptr(fds[1]), "root-loop")
	var stderr bytes.Buffer
	// -p: bash takes no startup file or function from the environment.
	cmd := exec.Command(h.bin, "/usr/bin/bash", "-pc", rootLoop)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = theirs, theirs, &stderr
	err = cmd.Start()
	theirs.Close()
	if err != nil {
		ours.Close()
		return noRoot{err}
	}
	out := bufio.NewReader(ours)
	if hello, _ := out.ReadString(0); hello == "ready\x00" {
		h.conn, h.out = ours, out
		go func() { _ = cmd.Wait() }()
		return nil
	}
	ours.Close()
	err = cmd.Wait()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 126 {
		return errCancelled
	}
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return noRoot{errors.New(msg)}
	}
	if err == nil {
		err = errors.New("the root helper did not start")
	}
	return noRoot{err}
}

// defaultPkexec is pkexec on PATH; DISKMAP_PKEXEC swaps in a stand-in so the
// UI end-to-end test never pops a real polkit prompt.
func defaultPkexec() string {
	if b := os.Getenv("DISKMAP_PKEXEC"); b != "" {
		return b
	}
	return "pkexec"
}
