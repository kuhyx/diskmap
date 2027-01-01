package pc

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func look(t int64, cpu float64) Row {
	return Row{T: t, D: 5, S: map[string]Stat{"cpu": {cpu, cpu}}, C: []float64{cpu, 0},
		A: map[string]App{"a": {CPU: cpu / 50, CPUPeak: cpu / 50}, "b": {Mem: 100, MemPeak: 100}}}
}

func TestStoreAndHistory(t *testing.T) {
	s := Open(t.TempDir())
	if ok, err := s.Claim(); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, _ := Open(s.dir).Claim(); ok {
		t.Error("two writers")
	}
	start := time.Now().Unix()/day*day - 3600 // over midnight, so a day is packed
	for at := start; at < start+7200; at += 5 {
		cpu := 20.0
		if at >= start+3600 {
			cpu = 60
		}
		if err := s.Add(look(at, cpu)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	for _, points := range []int{2, 120, 700} {
		h := s.History(start, start+7200, points)
		n := len(h.T)
		if n < points || math.Abs(h.S["cpu"].Mean[0]-20) > 0.01 || math.Abs(h.S["cpu"].Mean[n-1]-60) > 0.01 {
			t.Fatalf("%d points: %d %v", points, n, h.S["cpu"].Mean)
		}
		if got := h.Apps["a"][CPU]; math.Abs(got-0.8) > 0.01 {
			t.Errorf("mean of a program %v", got)
		}
		if h.Top["cpu"][0].Name != "a" || h.Top["mem"][0].Name != "b" || len(h.Cores) != 2 {
			t.Errorf("top %+v", h.Top)
		}
		if math.Abs(h.Seconds-7200) > 1 {
			t.Errorf("seconds %v", h.Seconds)
		}
	}
}

func TestAtopLogIsReadOnce(t *testing.T) {
	s, log := Open(t.TempDir()), filepath.Join(t.TempDir(), "atop_20260102")
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s.hasAtop(log) {
		t.Error("read before it was")
	}
	if err := s.writeDay(tiers[len(tiers)-1], "2026-01-02", "atop_20260102", []Row{{T: 1, D: 1}}); err != nil {
		t.Fatal(err)
	}
	if !s.hasAtop(log) {
		t.Error("would read it again")
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(log, later, later); err != nil {
		t.Fatal(err)
	}
	if s.hasAtop(log) {
		t.Error("atop wrote more, which is left out")
	}
}

func TestSlimKeepsTheSum(t *testing.T) {
	apps := map[string]App{}
	for i := range 200 {
		apps[string(rune('a'+i%26))+string(rune('a'+i/26))] = App{CPU: float64(i) / 100, CPUPeak: 3}
	}
	r := Row{D: 1, A: apps}.slim(5)
	if got := sum(r.A, CPU); math.Abs(got-199) > 0.01 || len(r.A) != 6 {
		t.Errorf("sum %v of %d", got, len(r.A))
	}
	if rest := r.A[Rest]; rest[CPUPeak] != rest[CPU] {
		t.Errorf("peaks of different times add up to %v, mean %v", rest[CPUPeak], rest[CPU])
	}
}

func TestLiveLook(t *testing.T) {
	s := NewSampler()
	time.Sleep(50 * time.Millisecond)
	x := s.Next()
	if len(x.Procs) == 0 || x.S["mem.size"][0] == 0 || len(x.C) == 0 {
		t.Fatalf("%d processes, %v", len(x.Procs), x.S)
	}
	if busy := x.S["cpu"][0] / 100 * float64(len(x.C)); sum(x.A, CPU) > busy+0.01 {
		t.Errorf("programs use %v of %v cores", sum(x.A, CPU), busy)
	}
}

func TestHistoryFillsUpToTheFirstFineRow(t *testing.T) {
	s := Open(t.TempDir())
	quarter := int64(1800000000) / 900 * 900
	// The fine rows begin 10 minutes into a quarter that an import covers.
	name := dayName(quarter)
	if err := s.writeDay(tiers[2], name, "atop", []Row{{T: quarter, D: 900, S: map[string]Stat{"cpu": {30, 30}}}}); err != nil {
		t.Fatal(err)
	}
	var fine []Row
	for at := quarter + 600; at < quarter+900; at += 10 {
		fine = append(fine, Row{T: at, D: 10, S: map[string]Stat{"cpu": {70, 70}}})
	}
	if err := s.writeDay(tiers[0], name, "fine", fine); err != nil {
		t.Fatal(err)
	}
	h := s.History(quarter, quarter+900, 90)
	for i, v := range h.S["cpu"].Mean {
		want := 30.0
		if h.T[i] >= quarter+600 {
			want = 70
		}
		if math.Abs(v-want) > 0.01 {
			t.Fatalf("%d s in: %v, want %v", h.T[i]-quarter, v, want)
		}
	}
}
