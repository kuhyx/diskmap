// Package pc measures this PC (CPU, RAM, GPU, network, disks, sensors and every
// process), keeps the history in small files and answers questions about it.
// It reads /proc, /sys and the kernel's socket list; nothing here needs root.
package pc

import (
	"math"
	"sort"
)

// Stat is the mean and the peak of one number over a stretch of time.
type Stat [2]float64

// App is what one program used: all its processes together.
type App [appFields]float64

// The fields of App. A peak keeps the highest value, the rest are means.
const (
	CPU     = iota // cores kept busy: 1.5 is one and a half
	CPUPeak        //
	Mem            // bytes of its own, without files and shared pages
	MemPeak        //
	Swap           // bytes
	Read           // disk bytes per second
	Write          //
	Rx             // network bytes per second
	Tx             //
	GPU            // percent of the GPU, where the driver tells
	VRAM           // bytes, where the driver tells
	GPUOpen        // processes that hold the GPU open
	Procs          // processes
	appFields
)

// Rest is the program name that stands for all the small ones of a row.
const Rest = "*"

// Row is one stretch of time: what a file line holds.
type Row struct {
	T int64           `json:"t"` // start, in unix seconds
	D float64         `json:"d"` // seconds that were measured
	S map[string]Stat `json:"s,omitempty"`
	C []float64       `json:"c,omitempty"` // load of each core, 0..100
	A map[string]App  `json:"a,omitempty"`
}

type statSum struct{ sum, d, peak float64 }

// acc adds rows up into one. Each part has its own clock, so a row without
// programs (an import) does not water down the programs of the next one.
type acc struct {
	d, dApps, dCores float64
	s                map[string]*statSum
	c                []float64
	a                map[string]*App
}

func newAcc() *acc { return &acc{s: map[string]*statSum{}, a: map[string]*App{}} }

func (a *acc) add(r Row) {
	if r.D <= 0 {
		return
	}
	a.d += r.D
	for k, v := range r.S {
		e := a.s[k]
		if e == nil {
			e = &statSum{peak: v[1]}
			a.s[k] = e
		}
		e.sum += v[0] * r.D
		e.d += r.D
		e.peak = math.Max(e.peak, v[1])
	}
	if len(r.C) > 0 {
		a.dCores += r.D
		for len(a.c) < len(r.C) {
			a.c = append(a.c, 0)
		}
		for i, v := range r.C {
			a.c[i] += v * r.D
		}
	}
	if len(r.A) > 0 {
		a.dApps += r.D
		for name, v := range r.A {
			e := a.a[name]
			if e == nil {
				e = &App{}
				a.a[name] = e
			}
			for i := range v {
				if i == CPUPeak || i == MemPeak {
					e[i] = math.Max(e[i], v[i])
				} else {
					e[i] += v[i] * r.D
				}
			}
		}
	}
}

func (a *acc) row(t int64) Row {
	r := Row{T: t, D: a.d, S: make(map[string]Stat, len(a.s)), A: make(map[string]App, len(a.a))}
	for k, v := range a.s {
		r.S[k] = Stat{v.sum / v.d, v.peak}
	}
	for _, v := range a.c {
		r.C = append(r.C, v/a.dCores)
	}
	for name, v := range a.a {
		out := *v
		for i := range out {
			if i != CPUPeak && i != MemPeak {
				out[i] /= a.dApps
			}
		}
		r.A[name] = out
	}
	return r
}

// The orders in which programs are ranked: by what one of them takes.
var ranks = map[string]func(App) float64{
	"cpu":  func(a App) float64 { return a[CPU] },
	"mem":  func(a App) float64 { return a[Mem] },
	"swap": func(a App) float64 { return a[Swap] },
	"disk": func(a App) float64 { return a[Read] + a[Write] },
	"net":  func(a App) float64 { return a[Rx] + a[Tx] },
	"gpu":  func(a App) float64 { return a[GPU]*1e12 + a[VRAM] + a[GPUOpen] },
}

// top names the n biggest programs by one rank, biggest first, without Rest.
func top(apps map[string]App, rank func(App) float64, n int) []string {
	names := make([]string, 0, len(apps))
	for name, a := range apps {
		if name != Rest && rank(a) > 0 {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := rank(apps[names[i]]), rank(apps[names[j]])
		if a != b {
			return a > b
		}
		return names[i] < names[j]
	})
	return names[:min(n, len(names))]
}

// capTo takes what the programs have over the total of the PC from the biggest
// of them. The kernel hands a process the disk use of each child that ends, all
// at once, so a terminal can seem to read more in a second than any disk can.
func capTo(apps map[string]App, field int, total float64) {
	for over := sum(apps, field) - total; over > 0; {
		most := ""
		for name, a := range apps {
			if most == "" || a[field] > apps[most][field] {
				most = name
			}
		}
		a := apps[most]
		if a[field] <= 0 {
			return
		}
		part := min(over, a[field])
		a[field] -= part
		if field == CPU {
			a[CPUPeak] = a[CPU]
		}
		over -= part
		apps[most] = a
	}
}

// slim keeps the n biggest programs of every rank, folds the others into Rest
// and rounds all numbers, so a row stays small on disk.
func (r Row) slim(n int) Row {
	keep := map[string]bool{Rest: true}
	for _, rank := range ranks {
		for _, name := range top(r.A, rank, n) {
			keep[name] = true
		}
	}
	apps := make(map[string]App, len(keep))
	var rest App
	for name, a := range r.A {
		if keep[name] && name != Rest {
			apps[name] = a.rounded()
			continue
		}
		for i := range a {
			if i == CPUPeak || i == MemPeak {
				rest[i] = max(rest[i], a[i]) // not all peak at the same time
			} else {
				rest[i] += a[i]
			}
		}
	}
	rest[CPUPeak] = max(rest[CPUPeak], rest[CPU])
	rest[MemPeak] = max(rest[MemPeak], rest[Mem])
	if rest != (App{}) {
		apps[Rest] = rest.rounded()
	}
	r.A = apps
	for k, v := range r.S {
		r.S[k] = Stat{round(v[0], 100), round(v[1], 100)}
	}
	for i, v := range r.C {
		r.C[i] = round(v, 10)
	}
	r.D = round(r.D, 10)
	return r
}

func round(v, by float64) float64 { return math.Round(v*by) / by }

func (a App) rounded() App {
	for i := range a {
		switch i {
		case CPU, CPUPeak:
			a[i] = round(a[i], 10000)
		case GPU, GPUOpen, Procs:
			a[i] = round(a[i], 100)
		default:
			a[i] = math.Round(a[i])
		}
	}
	return a
}
