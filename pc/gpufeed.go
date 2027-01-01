package pc

import (
	"encoding/json"
	"os"
	"time"
)

// GPUFeedPath is where the root helper (diskmap --gpu-feed) puts what nouveau
// tells only to root.
const GPUFeedPath = "/run/diskmap/gpu.json"

// gpuTotals is one state of the helper. The times only ever grow, so each
// reader takes the difference between its own looks. Was is the state a second
// before, so that the first look of a reader gives a load too.
type gpuTotals struct {
	At    int64            `json:"at"`   // ns
	Busy  int64            `json:"busy"` // ns with at least one job on the GPU
	Procs map[int]gpuTotal `json:"procs"`
	Was   *gpuTotals       `json:"was,omitempty"`
}

// gpuTotal is the share of one process: time in ns, memory in bytes.
type gpuTotal struct {
	Busy int64   `json:"busy"`
	Mem  float64 `json:"mem"`
}

// gpuUse is what one process takes of the GPU: percent and bytes.
type gpuUse struct{ load, mem float64 }

// gpuFeed turns the totals of the helper into loads.
type gpuFeed struct {
	path string
	was  gpuTotals
	load float64
	use  map[int]gpuUse
}

// next reads the helper's file. ok is false when no helper runs.
func (f *gpuFeed) next() (ok bool) {
	info, err := os.Stat(f.path)
	if err != nil || time.Since(info.ModTime()) > 10*time.Second {
		*f = gpuFeed{path: f.path}
		return false
	}
	var is gpuTotals
	if b, err := os.ReadFile(f.path); err != nil || json.Unmarshal(b, &is) != nil {
		return false
	}
	was := f.was
	if is.At == was.At {
		return f.use != nil // nothing new yet: the last loads still hold
	}
	f.was = is
	if was.At == 0 || is.At < was.At || is.Busy < was.Busy {
		// The first look, or the helper started again.
		if is.Was == nil || is.Was.At >= is.At {
			f.use = nil
			return false
		}
		was = *is.Was
	}
	percent := func(ns int64) float64 {
		return min(100, max(0, 100*float64(ns)/float64(is.At-was.At)))
	}
	f.load, f.use = percent(is.Busy-was.Busy), map[int]gpuUse{}
	for pid, p := range is.Procs {
		f.use[pid] = gpuUse{percent(p.Busy - was.Procs[pid].Busy), p.Mem}
	}
	return true
}
