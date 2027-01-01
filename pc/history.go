package pc

import (
	"math"
	"strconv"
)

// nums is a list in which a hole is null, as JSON knows no NaN.
type nums []float64

// MarshalJSON writes four digits that count, which is more than a screen shows.
func (n nums) MarshalJSON() ([]byte, error) {
	b := []byte{'['}
	for i, v := range n {
		if i > 0 {
			b = append(b, ',')
		}
		if math.IsNaN(v) {
			b = append(b, "null"...)
		} else {
			b = strconv.AppendFloat(b, v, 'g', 5, 64)
		}
	}
	return append(b, ']'), nil
}

// Series is one number over time: means and peaks.
type Series struct {
	Mean nums `json:"mean"`
	Peak nums `json:"peak"`
}

// AppSeries is one program in a chart.
type AppSeries struct {
	Name string `json:"name"`
	V    nums   `json:"v"`
}

// History answers what happened between two times.
type History struct {
	From    int64                  `json:"from"`
	To      int64                  `json:"to"`
	Step    int64                  `json:"step"`
	First   int64                  `json:"first"`   // the oldest row there is
	Seconds float64                `json:"seconds"` // with programs in them
	T       []int64                `json:"t"`
	S       map[string]Series      `json:"s"`
	Cores   []nums                 `json:"cores"` // a list for each core
	Top     map[string][]AppSeries `json:"top"`   // by rank
	Apps    map[string]App         `json:"apps"`  // means over the whole stretch
}

// chartApps is how many programs a chart draws: the colours run out after it.
const chartApps = 6

// spread cuts a row at the borders of steps and hands out the parts, so a long
// row fills every short step it covers.
func spread(r Row, length, step int64, each func(at int64, part Row)) {
	length = max(length, 1)
	for at := r.T - mod(r.T, step); at < r.T+length; at += step {
		part := r
		part.D = r.D * float64(min(at+step, r.T+length)-max(at, r.T)) / float64(length)
		each(at, part)
	}
}

func mod(a, b int64) int64 { return ((a % b) + b) % b }

// History reads [from, to) in about points steps. Where the best tier has no
// rows (before the recorder ran, or in the running hour) another one steps in.
func (s *Store) History(from, to int64, points int) *History {
	want := max(1, (to-from)/int64(max(1, points)))
	best := 0
	for i, t := range tiers {
		if t.step <= want {
			best = i
		}
	}
	step := max(want, tiers[best].step)
	// Whole steps of the clock, so a chart that runs on does not flicker.
	from -= mod(from, step)
	n := int((to - from + step - 1) / step)
	h := &History{From: from, To: to, Step: step, S: map[string]Series{}, Cores: []nums{}, Top: map[string][]AppSeries{}}
	for i := range n {
		h.T = append(h.T, from+int64(i)*step)
	}
	steps, all := make([]*acc, n), newAcc()
	add := func(r Row, length int64) {
		spread(r, length, step, func(at int64, part Row) {
			if i := int((at - from) / step); at >= from && i < n {
				if steps[i] == nil {
					steps[i] = newAcc()
				}
				steps[i].add(part)
				all.add(part)
			}
		})
	}
	lo, hi := to, from // what has been read so far
	take := func(t tier, a, b int64) {
		if a >= b {
			return
		}
		s.read(t, a, b, false, func(r Row) {
			start, end := r.T, r.T+t.step
			if a > from { // the other tier has what is before a, or after b
				start = max(start, a)
			}
			if b < to {
				end = min(end, b)
			}
			if start >= end {
				return
			}
			lo, hi = min(lo, start), max(hi, end)
			r.D *= float64(end-start) / float64(t.step)
			r.T = start
			add(r, end-start)
		})
	}
	take(tiers[best], from, to)
	for i := best + 1; i < len(tiers); i++ {
		take(tiers[i], from, lo)
	}
	for i := best - 1; i >= 0; i-- {
		take(tiers[i], max(hi, from), to)
	}
	h.Seconds = all.dApps
	h.First, _ = s.span(tiers[len(tiers)-1], false)
	if first, _ := s.span(tiers[0], false); h.First == 0 || first > 0 && first < h.First {
		h.First = first
	}
	h.fill(steps, all.row(from))
	return h
}

func holes(n int) nums {
	v := make(nums, n)
	for i := range v {
		v[i] = math.NaN()
	}
	return v
}

func (h *History) fill(steps []*acc, all Row) {
	n := len(steps)
	h.Apps = all.slim(40).A
	for range all.C {
		h.Cores = append(h.Cores, holes(n))
	}
	for key := range all.S {
		h.S[key] = Series{holes(n), holes(n)}
	}
	for name, rank := range ranks {
		for _, app := range top(all.A, rank, chartApps) {
			h.Top[name] = append(h.Top[name], AppSeries{app, holes(n)})
		}
	}
	for i, a := range steps {
		if a == nil {
			continue
		}
		r := a.row(0)
		for key, v := range r.S {
			h.S[key].Mean[i], h.S[key].Peak[i] = v[0], v[1]
		}
		for c, v := range r.C {
			h.Cores[c][i] = v
		}
		if len(r.A) == 0 {
			continue
		}
		for name, rank := range ranks {
			for _, line := range h.Top[name] {
				v := r.A[line.Name]
				line.V[i] = rank(v)
				if name == "gpu" { // the rank mixes three numbers; show one
					line.V[i] = v[GPU]
				}
			}
		}
	}
}
