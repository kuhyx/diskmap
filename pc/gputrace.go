package pc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// nouveau has no load to read, but the kernel's GPU scheduler tells root when
// it gives a job to the card and when the card is done with it. From that
// follows how long the card was busy, and for whom.

type fence struct{ ring, number uint64 }

type gpuJob struct {
	client uint64
	start  int64
}

// gpuClock adds up the busy time. Jobs of several clients on the card at once
// share the time evenly, so the shares add up to the load.
type gpuClock struct {
	now, busy int64
	jobs      map[fence]gpuJob
	count     map[uint64]int   // client -> its jobs on the card
	used      map[uint64]int64 // client -> ns
}

func newGPUClock(now int64) *gpuClock {
	return &gpuClock{now: now, jobs: map[fence]gpuJob{}, count: map[uint64]int{}, used: map[uint64]int64{}}
}

// jobLimit is how long a job may run. nouveau gives up after 10 seconds, so
// the end of an older one was missed.
const jobLimit = int64(20 * time.Second)

func (c *gpuClock) advance(now int64) {
	d := now - c.now
	if d <= 0 {
		return // events of two cores can be a hair out of order
	}
	c.now = now
	if n := int64(len(c.count)); n > 0 {
		c.busy += d
		for client := range c.count {
			c.used[client] += d / n
		}
	}
}

func (c *gpuClock) drop(f fence, j gpuJob) {
	delete(c.jobs, f)
	if c.count[j.client]--; c.count[j.client] <= 0 {
		delete(c.count, j.client)
	}
}

func (c *gpuClock) expire() {
	for f, j := range c.jobs {
		if c.now-j.start > jobLimit {
			c.drop(f, j)
		}
	}
}

// line takes one line of the trace:
//
//	kworker/1:0-405 [001] ..... 20521.079739: drm_sched_job_run: dev=0000:01:00.0, fence=485230:751132, ring=…, client_id:5958
//	kworker/1:0-405 [001] d..1. 20521.080400: drm_sched_job_done: fence=485230:751132 signaled
func (c *gpuClock) line(line, dev string) {
	head, event, ok := strings.Cut(line, ": drm_sched_job_")
	if !ok {
		return
	}
	at, err := strconv.ParseFloat(head[strings.LastIndexByte(head, ' ')+1:], 64)
	_, ids, ok := strings.Cut(event, "fence=")
	if err != nil || !ok {
		return
	}
	ids = ids[:max(0, strings.IndexAny(ids+",", ", "))]
	ring, number, _ := strings.Cut(ids, ":")
	var f fence
	if f.ring, err = strconv.ParseUint(ring, 10, 64); err != nil {
		return
	}
	if f.number, err = strconv.ParseUint(number, 10, 64); err != nil {
		return
	}
	c.advance(int64(at * 1e9))
	switch {
	case strings.HasPrefix(event, "run: dev="+dev+","):
		_, id, _ := strings.Cut(event, "client_id:")
		client, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
		if _, twice := c.jobs[f]; err != nil || twice {
			return
		}
		c.jobs[f] = gpuJob{client, c.now}
		c.count[client]++
	case strings.HasPrefix(event, "done:"):
		// A ring ends its jobs in order, so this also ends any before it.
		for g, j := range c.jobs {
			if g.ring == f.ring && g.number <= f.number {
				c.drop(g, j)
			}
		}
	}
}

var clientLine = regexp.MustCompile(`^\s*.*?\s(\d+)\s+\d+\s+[yn]\s+[yn]\s+\d+\s+\d+\s.*\s(\d+)\s*$`)

// gpuClients reads which process a client of the card is.
func gpuClients(text string) map[uint64]int {
	out := map[uint64]int{}
	for line := range strings.Lines(text) {
		if m := clientLine.FindStringSubmatch(line); m != nil {
			id, _ := strconv.ParseUint(m[2], 10, 64)
			out[id], _ = strconv.Atoi(m[1])
		}
	}
	return out
}

// gpuMemory adds up what each process has mapped on the card. That includes
// system memory the card may use; nouveau does not say which is which.
func gpuMemory(text string) map[int]float64 {
	type part struct{ object, offset string }
	out, seen, pid := map[int]float64{}, map[part]float64{}, 0
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(line, "DRM GPU VA space ("); ok {
			name, _, _ := strings.Cut(rest, "]) ")
			pid, _ = strconv.Atoi(name[strings.LastIndexByte(name, '[')+1:])
			clear(seen)
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 6 || pid == 0 {
			continue
		}
		size, err := strconv.ParseUint(strings.TrimSpace(f[2]), 0, 64)
		object, e := strconv.ParseUint(strings.TrimSpace(f[4]), 0, 64)
		if err != nil || e != nil || object == 0 {
			continue
		}
		// One piece can be mapped at several places; it counts once.
		at := part{f[4], f[5]}
		if more := float64(size) - seen[at]; more > 0 {
			out[pid] += more
			seen[at] += more
		}
	}
	return out
}

func monotonic() int64 {
	var ts syscall.Timespec
	syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1, uintptr(unsafe.Pointer(&ts)), 0)
	return ts.Nano()
}

const (
	tracing = "/sys/kernel/tracing/instances/diskmap"
	debugfs = "/sys/kernel/debug/dri"
)

// GPUFeed writes GPUFeedPath each second until ctx ends. It needs root. It
// uses a trace buffer of its own, so other users of tracing are left alone.
func GPUFeed(ctx context.Context) error {
	g := findGPU("/sys", "/dev")
	if g == nil || g.Driver != "nouveau" {
		return errors.New("no card runs on nouveau: nothing to do")
	}
	dir, err := filepath.EvalSymlinks(g.dir)
	if err != nil {
		return err
	}
	dev := filepath.Base(dir) // 0000:01:00.0
	if err := os.Mkdir(tracing, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	defer os.Remove(tracing)
	set := func(file, v string) error { return os.WriteFile(filepath.Join(tracing, file), []byte(v), 0) }
	events := []string{"events/gpu_scheduler/drm_sched_job_run/enable", "events/gpu_scheduler/drm_sched_job_done/enable"}
	for _, err := range []error{set("trace_clock", "mono"), set("buffer_size_kb", "256"), set(events[0], "1"), set(events[1], "1")} {
		if err != nil {
			return err
		}
	}
	defer func() { _, _ = set(events[0], "0"), set(events[1], "0") }()
	pipe, err := syscall.Open(filepath.Join(tracing, "trace_pipe"), syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(pipe) // before the events stop and the buffer goes

	clock, buf := newGPUClock(monotonic()), make([]byte, 64<<10)
	var rest []byte
	total, pids := gpuTotals{Procs: map[int]gpuTotal{}}, map[uint64]int{}
	var memory time.Time // when to read it next
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for i := 1; ; i++ {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		for {
			n, err := syscall.Read(pipe, buf)
			if n <= 0 || err != nil {
				break
			}
			rest = append(rest, buf[:n]...)
			for {
				end := bytes.IndexByte(rest, '\n')
				if end < 0 {
					break
				}
				clock.line(string(rest[:end]), dev)
				rest = rest[end+1:]
			}
		}
		if i%4 != 0 {
			continue
		}
		clock.advance(monotonic())
		clock.expire()
		for id, pid := range gpuClients(readText(filepath.Join(debugfs, dev, "clients"))) {
			pids[id] = pid
		}
		if time.Now().After(memory) {
			// The list holds up the frames of a program while it is written: 10 ms
			// for a big game. So the longer it takes, the less often it is read.
			from := time.Now()
			mem := gpuMemory(readText(filepath.Join(debugfs, dev, "gpuvas")))
			memory = time.Now().Add(max(time.Minute, 25000*time.Since(from)))
			for pid, p := range total.Procs {
				p.Mem = mem[pid]
				total.Procs[pid] = p
			}
			for pid, v := range mem {
				p := total.Procs[pid]
				p.Mem = v
				total.Procs[pid] = p
			}
		}
		if err := total.write(clock, pids); err != nil {
			return err
		}
	}
}

// settle moves the time of each client to its process, and forgets processes
// that ended.
func (t *gpuTotals) settle(c *gpuClock, pids map[uint64]int, alive func(int) bool) {
	t.At, t.Busy = c.now, c.busy
	for id, ns := range c.used {
		if pid := pids[id]; pid != 0 {
			p := t.Procs[pid]
			p.Busy += ns
			t.Procs[pid] = p
		}
		delete(c.used, id)
	}
	for pid := range t.Procs {
		if !alive(pid) {
			delete(t.Procs, pid)
		}
	}
	for id, pid := range pids {
		if !alive(pid) {
			delete(pids, id)
		}
	}
}

func (t *gpuTotals) write(c *gpuClock, pids map[uint64]int) error {
	if t.At > 0 {
		t.Was = &gpuTotals{At: t.At, Busy: t.Busy, Procs: maps.Clone(t.Procs)}
	}
	t.settle(c, pids, func(pid int) bool {
		_, err := os.Stat("/proc/" + strconv.Itoa(pid))
		return err == nil
	})
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if err := os.WriteFile(GPUFeedPath+".new", b, 0o644); err != nil {
		return err
	}
	return os.Rename(GPUFeedPath+".new", GPUFeedPath)
}
