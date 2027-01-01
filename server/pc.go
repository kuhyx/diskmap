package server

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/kuhyx/diskmap/pc"
)

const (
	liveEvery = 2 * time.Second
	liveRest  = 10 * time.Second // nobody asked for this long: stop measuring
)

// pcWatch measures the PC while a page asks for it.
type pcWatch struct {
	store *pc.Store

	mu      sync.Mutex
	running bool
	asked   time.Time
	facts   pc.Facts
	sample  pc.Sample
}

// now gives the last look, and starts to look when nothing does so yet.
func (p *pcWatch) now() (pc.Sample, pc.Facts) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = time.Now()
	if !p.running {
		s := pc.NewSampler()
		time.Sleep(300 * time.Millisecond) // a rate needs two looks
		p.facts, p.sample, p.running = s.Facts(), s.Next(), true
		go p.run(s)
	}
	return p.sample, p.facts
}

func (p *pcWatch) run(s *pc.Sampler) {
	for {
		time.Sleep(liveEvery)
		x := s.Next()
		p.mu.Lock()
		p.sample = x
		if time.Since(p.asked) > liveRest {
			p.running = false
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
	}
}

// Record writes the history while this program runs, if no recorder does.
func (s *Server) Record(ctx context.Context) error {
	if ok, err := s.pc.store.Claim(); !ok {
		return err
	}
	return pc.Record(ctx, s.pc.store)
}

func (s *Server) pcLive(w http.ResponseWriter, r *http.Request) {
	x, facts := s.pc.now()
	if r.URL.Query().Get("procs") == "" {
		x.Procs = nil
	}
	writeJSON(w, map[string]any{"now": x, "facts": facts})
}

func (s *Server) pcHistory(w http.ResponseWriter, r *http.Request) {
	from, err1 := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	to, err2 := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
	if err1 != nil || err2 != nil || from < 0 || to <= from || to-from > 50*366*86400 {
		http.Error(w, "bad range", http.StatusBadRequest)
		return
	}
	writeJSON(w, s.pc.store.History(from, to, intParam(r, "points", 300, 1, 2000)))
}
