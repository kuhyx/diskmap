package pc

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestGPUClock(t *testing.T) {
	c := newGPUClock(100e9)
	for _, line := range []string{
		"# tracer: nop",
		" a b-1 [001] ..... 100.000000: drm_sched_job_run: dev=0000:01:00.0, fence=7:1, ring=nouveau_sched, job count:0, hw job count:3, client_id:5",
		" a b-1 [001] ..... 100.000000: drm_sched_job_run: dev=0000:01:00.0, fence=7:2, ring=nouveau_sched, job count:0, hw job count:3, client_id:5",
		" a b-1 [001] ..... 100.000000: drm_sched_job_run: dev=0000:02:00.0, fence=9:1, ring=gfx, job count:0, hw job count:3, client_id:8",
		" a b-1 [001] ..... 101.000000: drm_sched_job_run: dev=0000:01:00.0, fence=8:4, ring=nouveau_sched, job count:0, hw job count:3, client_id:6",
		"CPU:3 [LOST 12 EVENTS]",
		" a b-1 [001] d..1. 103.000000: drm_sched_job_done: fence=7:2 signaled", // also ends 7:1
		" a b-1 [001] d..1. 104.000000: drm_sched_job_done: fence=8:4 signaled",
		" a b-1 [001] d..1. 104.500000: drm_sched_job_done: fence=8:9 signaled",
	} {
		c.line(line, "0000:01:00.0")
	}
	c.advance(110e9)
	// 5 alone for 1 s, both for 2 s, 6 alone for 1 s, then nothing.
	if c.busy != 4e9 || c.used[5] != 2e9 || c.used[6] != 2e9 || len(c.jobs) != 0 {
		t.Fatalf("%+v", c)
	}
	c.line(" a-1 [001] ..... 110.000000: drm_sched_job_run: dev=0000:01:00.0, fence=7:3, ring=x, client_id:5", "0000:01:00.0")
	c.advance(140e9)
	if c.expire(); len(c.jobs) != 0 || len(c.count) != 0 {
		t.Error("a job whose end was missed stays")
	}
}

func TestGPUProcesses(t *testing.T) {
	pids := gpuClients(`             command  tgid dev master a   uid      magic       name    id
                Xorg 3082294   0   y    y     0          0   <unset>   5955
        Web Content  251284 128   n    n  1000          0   <unset>   8245
`)
	if len(pids) != 2 || pids[5955] != 3082294 || pids[8245] != 251284 {
		t.Errorf("clients %v", pids)
	}
	mem := gpuMemory(`DRM GPU VA space (a b[12]) [0x0000000000000000;0x0000800000000000]
Kernel reserved node [0x0000008000000000;0x0000010000000000]

 VAs | start              | range              | end                | object             | object offset
-------------------------------------------------------------------------------------------------------------
     | 0x0000003ffc560000 | 0x0000000000200000 | 0x0000003ffc760000 | 0xffff8e6256d3f400 | 0x0000000000000000
     | 0x0000003ffd560000 | 0x0000000000200000 | 0x0000003ffd760000 | 0xffff8e6256d3f400 | 0x0000000000000000
     | 0x0000003ffe560000 | 0x0000000000100000 | 0x0000003ffe760000 | 0xffff8e6256d3f400 | 0x0000000000200000
     | 0x0000003fff560000 | 0x0000000000200000 | 0x0000003fff760000 | 0x0000000000000000 | 0x0000000000000000

 VA regions  | start              | range              | end                
----------------------------------------------------------------------------
             | 0x0000003ffc560000 | 0x0000000000200000 | 0x0000003ffc760000
`)
	if len(mem) != 1 || mem[12] != 3<<20 {
		t.Errorf("memory %v", mem)
	}
	c := newGPUClock(0)
	c.now, c.busy = 9, 8
	c.used[5955], c.used[8245], c.used[1] = 5, 2, 1
	total := gpuTotals{Procs: map[int]gpuTotal{3082294: {Busy: 10}}}
	total.settle(c, pids, func(pid int) bool { return pid != 251284 })
	if total.Busy != 8 || len(total.Procs) != 1 || total.Procs[3082294].Busy != 15 || len(pids) != 1 || len(c.used) != 0 {
		t.Errorf("%+v %v", total, pids)
	}
}

func TestGPUFeed(t *testing.T) {
	f := gpuFeed{path: filepath.Join(t.TempDir(), "gpu.json")}
	if f.next() {
		t.Error("a load without a helper")
	}
	put := func(is gpuTotals) {
		b, _ := json.Marshal(is)
		if err := os.WriteFile(f.path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(gpuTotals{At: 1e9, Busy: 5e8, Procs: map[int]gpuTotal{4: {1e8, 7}}})
	if f.next() {
		t.Error("a load after one look")
	}
	put(gpuTotals{At: 3e9, Busy: 2e9, Procs: map[int]gpuTotal{4: {11e8, 9}}})
	for range 2 { // the second look finds nothing new and keeps the numbers
		if !f.next() || math.Abs(f.load-75) > 0.01 || math.Abs(f.use[4].load-50) > 0.01 || f.use[4].mem != 9 {
			t.Fatalf("%+v", f)
		}
	}
	put(gpuTotals{At: 1e9})
	if f.next() {
		t.Error("the helper started again")
	}
	f = gpuFeed{path: f.path} // the first look at a helper that runs
	put(gpuTotals{At: 3e9, Busy: 2e9, Procs: map[int]gpuTotal{4: {11e8, 9}}, Was: &gpuTotals{At: 2e9, Busy: 1e9, Procs: map[int]gpuTotal{4: {7e8, 9}}}})
	if !f.next() || math.Abs(f.load-100) > 0.01 || math.Abs(f.use[4].load-40) > 0.01 {
		t.Errorf("the first look: %+v", f)
	}
}
