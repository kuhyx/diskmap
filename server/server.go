// Package server exposes a finished or running scan over loopback HTTP.
//
// Safety model: the listener binds 127.0.0.1 only; every request must carry
// a loopback Host header (stops DNS rebinding); /api/* needs the per-run
// token in X-Token (a custom header also forces a CORS preflight, which is
// never answered); /api/delete also rejects a foreign Origin and any path
// that is a scan root, outside the roots, or not in the scanned tree;
// /api/open opens only what is in the scanned tree. /api/pc/* only reads.
package server

import (
	"encoding/json"
	"io/fs"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kuhyx/diskmap/pc"
	"github.com/kuhyx/diskmap/scan"
)

// Server serves one scan.
type Server struct {
	// scanner starts the scan on its first call: a page that only watches the
	// PC needs none.
	scanner func() *scan.Scanner
	pc      *pcWatch
	token   string
	web     fs.FS
	// elevate deletes one resolved path as root; owner reports pacman
	// ownership. Both are swapped out in tests.
	elevate func(path string) error
	owner   func(path string) bool
	// open shows a path in its default app; nil when there is no xdg-open.
	open func(path string) error

	jobs    sync.Map // id -> *job, kept so a slow page can still ask
	lastJob atomic.Int64
}

// New returns the server. The scan starts when something first asks for it.
func New(opts scan.Options, token string, web fs.FS) *Server {
	return &Server{
		scanner: sync.OnceValue(func() *scan.Scanner { return scan.Start(opts) }),
		pc:      &pcWatch{store: pc.Open(pc.DefaultDir())},
		token:   token, web: web,
		elevate: pkexecElevator(defaultPkexec()), owner: pacmanOwned,
		open: xdgOpener(),
	}
}

// Wait blocks until the scan has finished.
func (s *Server) Wait() { s.scanner().Wait() }

func (s *Server) tree() *scan.Tree {
	if !s.scanner().Progress().Done {
		return nil
	}
	return s.scanner().Wait()
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page("index.html"))
	mux.HandleFunc("GET /pc.html", s.page("pc.html"))
	mux.Handle("GET /", http.FileServerFS(s.web))
	mux.HandleFunc("GET /api/progress", s.api(s.progress))
	mux.HandleFunc("GET /api/tree", s.api(s.treeHandler))
	mux.HandleFunc("POST /api/delete", s.api(s.deleteHandler))
	mux.HandleFunc("POST /api/open", s.api(s.openHandler))
	mux.HandleFunc("GET /api/job", s.api(s.jobHandler))
	mux.HandleFunc("GET /api/pc/live", s.api(s.pcLive))
	mux.HandleFunc("GET /api/pc/history", s.api(s.pcHistory))
	return s.guard(mux)
}

func loopbackHost(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	return h == "127.0.0.1" || h == "localhost"
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) api(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != s.token {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// page serves an HTML file with the token of this run in it.
func (s *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, err := fs.ReadFile(s.web, name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(strings.ReplaceAll(string(b), "{{TOKEN}}", s.token)))
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) progress(w http.ResponseWriter, _ *http.Request) {
	p := s.scanner().Progress()
	out := map[string]any{"open": s.open != nil}
	if t := s.tree(); t != nil {
		p.Files, p.Bytes = t.Totals() // these follow deletes
		out["roots"] = t.Roots()
	}
	out["progress"] = p
	writeJSON(w, out)
}

// Node is an entry with (part of) its subtree.
type Node struct {
	scan.Entry
	Kids     []*Node `json:"kids,omitempty"`
	More     int     `json:"more,omitempty"`     // children left out: too small or over the limit
	MoreSize int64   `json:"moreSize,omitempty"` // their total size
	End      *End    `json:"end,omitempty"`
}

// End is the folder at the bottom of a chain in which each folder holds over
// 95% of the one above it; the UI shows such a chain as one item.
type End struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

func intParam(r *http.Request, name string, def, lo, hi int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return max(lo, min(hi, v))
}

func (s *Server) treeHandler(w http.ResponseWriter, r *http.Request) {
	t := s.tree()
	if t == nil {
		http.Error(w, "scan running", http.StatusServiceUnavailable)
		return
	}
	e := t.Lookup(r.URL.Query().Get("path"))
	if e == nil {
		http.NotFound(w, r)
		return
	}
	if parts := intParam(r, "parts", 0, 0, 20000); parts > 0 {
		// The map: all the way down to the files, without what is too small to
		// see. Each level holds at most parts items, so this stays small.
		writeJSON(w, build(t, e, math.MaxInt, math.MaxInt, max(1, e.Size/int64(parts))))
		return
	}
	depth := intParam(r, "depth", 1, 0, 4)
	limit := intParam(r, "limit", 500, 1, 5000)
	writeJSON(w, build(t, e, depth, limit, 0))
}

func build(t *scan.Tree, e *scan.Entry, depth, limit int, minSize int64) *Node {
	n := &Node{Entry: *e}
	if !e.IsDir {
		return n
	}
	if end := t.ChainEnd(e); end != nil {
		n.End = &End{Path: end.Path, Size: end.Size}
	}
	if depth == 0 {
		return n
	}
	kids, more, moreSize := t.Biggest(e, minSize, limit)
	n.More, n.MoreSize = more, moreSize
	n.Kids = make([]*Node, 0, len(kids))
	for _, k := range kids {
		n.Kids = append(n.Kids, build(t, k, depth-1, limit, minSize))
	}
	return n
}
