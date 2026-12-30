package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// openGrace is how long an opener may take to fail. xdg-open can stay up for
// as long as the app it started, so one that still runs after this has worked.
const openGrace = time.Second

// xdgOpener returns what opens a path in its default app (a folder in the file
// manager), or nil when xdg-open is not installed.
func xdgOpener() func(string) error {
	bin, err := exec.LookPath("xdg-open")
	if err != nil {
		return nil
	}
	return func(path string) error { return openWith(bin, path, openGrace) }
}

func openWith(bin, path string, grace time.Duration) error {
	cmd := exec.Command(bin, path)
	// Its own session: Ctrl-C on diskmap must not close the opened app.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			return errors.New("no app could open it")
		}
	case <-time.After(grace):
	}
	return nil
}

// openHandler opens one scanned path in its default app.
func (s *Server) openHandler(w http.ResponseWriter, r *http.Request) {
	t := s.tree()
	if t == nil {
		http.Error(w, "scan running", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res := Result{Path: req.Path}
	if s.open == nil {
		res.Error = "xdg-open is not installed"
	} else if req.Path == "" || t.Lookup(req.Path) == nil {
		res.Error = notScanned
	} else if _, err := os.Stat(req.Path); err != nil {
		res.Error = errText(err)
	} else if err := s.open(req.Path); err != nil {
		res.Error = err.Error()
	}
	res.OK = res.Error == ""
	writeJSON(w, res)
}
