package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/kuhyx/diskmap/scan"
	"github.com/kuhyx/diskmap/trash"
)

const (
	// replyGrace: a delete that ends this fast is answered with its results
	// right away; a slower one is answered with its progress and runs on.
	replyGrace = 50 * time.Millisecond
	// pollWait: how long /api/job holds a request while the job still runs.
	pollWait = 100 * time.Millisecond
)

// Result reports what happened to one path of a delete request.
type Result struct {
	Path  string `json:"path"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// NeedsRoot: the unprivileged attempt hit EACCES/EPERM; the UI may ask
	// again with elevate. Owned: pacman owns the path (a hint, never a block).
	NeedsRoot bool `json:"needs_root,omitempty"`
	Owned     bool `json:"owned,omitempty"`
	// Cancelled: the polkit prompt was dismissed; nothing to report.
	Cancelled bool `json:"cancelled,omitempty"`
}

// Job is the state of one delete request. Removed and Total count files and
// folders; Results is set once Done.
type Job struct {
	ID      int64    `json:"id"`
	Done    bool     `json:"done"`
	Removed int64    `json:"removed"`
	Total   int64    `json:"total"`
	Results []Result `json:"results,omitempty"`
}

type job struct {
	id      int64
	total   int64
	removed atomic.Int64
	results []Result      // only read after done
	done    chan struct{} // closed when every path was handled
}

// status waits up to wait for the job to end and reports where it is.
func (j *job) status(wait time.Duration) Job {
	out := Job{ID: j.id, Total: j.total}
	select {
	case <-j.done:
		out.Done, out.Results = true, j.results
	case <-time.After(wait):
	}
	out.Removed = j.removed.Load()
	return out
}

func (s *Server) deleteHandler(w http.ResponseWriter, r *http.Request) {
	t := s.tree()
	if t == nil {
		http.Error(w, "scan running", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Paths     []string `json:"paths"`
		Permanent bool     `json:"permanent"`
		Elevate   bool     `json:"elevate"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, s.startDelete(t, req.Paths, req.Permanent, req.Elevate).status(replyGrace))
}

func (s *Server) jobHandler(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	j, ok := s.jobs.Load(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, j.(*job).status(pollWait))
}

// startDelete checks every path, takes the good ones out of the tree at once
// and deletes them in the background. Each path is independent, so one
// failure never stops the rest. elevate (permanent only) skips the
// unprivileged attempt and runs the root delete on the resolved path; the
// user may still dismiss its prompt, so those stay in the tree until gone.
func (s *Server) startDelete(t *scan.Tree, paths []string, permanent, elevate bool) *job {
	j := &job{id: s.lastJob.Add(1), results: make([]Result, len(paths)), done: make(chan struct{})}
	s.jobs.Store(j.id, j)
	held := make([]*scan.Detached, len(paths))
	counts := make([]int64, len(paths))
	for i, p := range paths {
		res := &j.results[i]
		res.Path = p
		if res.Error = refusal(t, p); res.Error != "" {
			continue
		}
		if elevate {
			if !permanent {
				res.Error = "elevated delete must be permanent"
			} else if e := t.Lookup(p); e != nil {
				counts[i] = e.Count
			}
		} else if held[i] = t.Detach(p); held[i] == nil {
			res.Error = notScanned // another request took it since the check
		} else {
			counts[i] = held[i].Count
		}
		j.total += counts[i]
	}
	go func() {
		defer close(j.done)
		var handled int64
		var denied error // no root access: do not ask again for the rest
		for i := range j.results {
			res := &j.results[i]
			if res.Error != "" {
				continue
			}
			if elevate {
				if err := s.deleteElevated(t, res, denied); errors.As(err, new(noRoot)) {
					denied = err
				}
			} else {
				s.deleteHeld(t, res, held[i], permanent, &j.removed)
			}
			handled += counts[i]
			j.removed.Store(handled) // the scan's count, whatever the disk held
		}
	}()
	return j
}

const notScanned = "not in the scanned tree"

// refusal says why p must not be deleted, or "".
func refusal(t *scan.Tree, p string) string {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return "path must be absolute and clean"
	}
	root := t.Root(p)
	switch {
	case root == "":
		return "outside the scanned roots"
	case root == p:
		return "refusing to delete a scan root"
	case isProtected(p):
		return "refusing to delete a protected path"
	case t.Lookup(p) == nil:
		return notScanned
	}
	return ""
}

// deleteHeld deletes one detached path; what is left after a failure goes
// back into the tree.
func (s *Server) deleteHeld(t *scan.Tree, res *Result, held *scan.Detached, permanent bool, removed *atomic.Int64) {
	var err error
	if permanent {
		err = trash.Delete(res.Path, removed)
	} else {
		err = trash.Trash(res.Path)
	}
	if err == nil {
		res.OK = true
		return
	}
	t.Restore(held)
	// Trash is one rename, so a failure left everything as it was, unless the
	// path was gone already. A failed wipe may have removed a part.
	if _, gone := os.Lstat(res.Path); permanent || gone != nil {
		t.Refresh(res.Path)
	}
	res.Error = errText(err)
	if errors.Is(err, fs.ErrPermission) {
		res.NeedsRoot = true
		res.Owned = s.owner(res.Path)
	}
}

// deleteElevated runs the root delete for an already-guarded path and returns
// its error. denied is the answer an earlier path of the request got when it
// asked for root access; it then holds for this path too.
func (s *Server) deleteElevated(t *scan.Tree, res *Result, denied error) error {
	real, err := resolveElevated(res.Path)
	if err != nil {
		res.Error = errText(err)
		return err
	}
	if err = denied; err == nil {
		err = s.elevate(real)
	}
	if errors.Is(err, errCancelled) {
		res.Cancelled = true
		return err
	}
	t.Refresh(res.Path) // the tree path, not the resolved one
	if err != nil {
		res.Error = err.Error()
		return err
	}
	res.OK = true
	return nil
}

// errText drops the paths Go wraps around a syscall error ("rename a b:
// permission denied" -> "permission denied"); the UI already shows the path.
func errText(err error) string {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &le):
		return le.Err.Error()
	case errors.As(err, &pe):
		return pe.Err.Error()
	}
	return err.Error()
}
