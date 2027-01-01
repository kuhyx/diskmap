package pc

import (
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func splitLines(s string) []string  { return strings.Split(s, "\n") }
func splitFields(s string) []string { return strings.Fields(s) }

// zip pairs a line of names with the line of values below it.
func zip(names, values string) map[string]float64 {
	m, v := map[string]float64{}, strings.Fields(values)
	for i, k := range strings.Fields(names) {
		if i < len(v) {
			m[k] = num(v[i])
		}
	}
	return m
}

func isTunnel(name string) bool {
	for _, p := range []string{"wg", "tun", "tap", "tailscale", "ppp"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Proc is one process as it is now.
type Proc struct {
	PID     int     `json:"pid"`
	PPID    int     `json:"ppid"`
	Name    string  `json:"name"`
	Cmd     string  `json:"cmd"`
	User    string  `json:"user"`
	State   string  `json:"state"`
	Threads int     `json:"threads"`
	Start   int64   `json:"start"`
	CPU     float64 `json:"cpu"`
	Mem     float64 `json:"mem"`
	Swap    float64 `json:"swap"`
	Read    float64 `json:"read"`
	Write   float64 `json:"write"`
	Rx      float64 `json:"rx"`
	Tx      float64 `json:"tx"`
	GPU     float64 `json:"gpu"`
	VRAM    float64 `json:"vram"`
	GPUOpen bool    `json:"gpuOpen"`
}

// tracked is what is kept of a process between two looks.
type tracked struct {
	Proc
	comm              string
	startTick         float64
	cpuWas, kidsWas   float64
	readWas, writeWas float64
	busyWas           float64
	named, look       int
	mine              bool
	gpuFiles          []string
}

// tracker follows the processes and their connections.
type tracker struct {
	dir     string
	uid     uint32
	boot    int64
	looks   int
	procs   map[int]*tracked
	users   map[uint32]string
	socks   map[uint32]sock
	owner   map[uint32]int // socket -> pid
	scanned time.Time
	gpuUse  map[int]gpuUse // from the root helper, which sees all users
}

func newTracker(dir string) tracker {
	return tracker{
		dir: dir, uid: uint32(os.Getuid()), boot: int64(parseCPU(readText(dir + "/stat")).count["btime"]),
		procs: map[int]*tracked{}, users: map[uint32]string{}, owner: map[uint32]int{},
	}
}

func (t *tracker) userName(uid uint32) string {
	if name, ok := t.users[uid]; ok {
		return name
	}
	name := strconv.Itoa(int(uid))
	if u, err := user.LookupId(name); err == nil {
		name = u.Username
	}
	t.users[uid] = name
	return name
}

// look reads every process. first: there is no look before, so what a process
// has used so far is not news.
func (t *tracker) look(dt float64, first bool) ([]Proc, map[string]App) {
	t.looks++
	names, _ := os.ReadDir(t.dir)
	var pids []int
	here := map[int]bool{}
	for _, e := range names {
		if pid, err := strconv.Atoi(e.Name()); err == nil {
			pids, here[pid] = append(pids, pid), true
		}
	}
	// The kernel adds the time and the disk use of a child that ended to its
	// parent. What was seen of it while it ran is counted already; what was not
	// (a child that lived for less than one look) goes to the parent.
	for pid, p := range t.procs {
		if parent := t.procs[p.PPID]; !here[pid] && parent != nil {
			parent.kidsWas += p.cpuWas + p.kidsWas
			parent.readWas += p.readWas
			parent.writeWas += p.writeWas
		}
	}
	for _, pid := range pids {
		t.read(pid, dt, first)
	}
	for pid, p := range t.procs {
		if p.look != t.looks {
			delete(t.procs, pid)
		}
	}
	strays := t.network(dt, first)
	procs, apps := make([]Proc, 0, len(t.procs)), map[string]App{}
	gpuSeen := map[string]bool{}
	for _, p := range t.procs {
		t.graphics(p, dt, gpuSeen)
		procs = append(procs, p.Proc)
		a := apps[p.Name]
		open := 0.0
		if p.GPUOpen {
			open = 1
		}
		for i, v := range (App{p.CPU, p.CPU, p.Mem, p.Mem, p.Swap, p.Read, p.Write, p.Rx, p.Tx, p.GPU, p.VRAM, open, 1}) {
			a[i] += v
		}
		apps[p.Name] = a
	}
	for name, a := range strays {
		b := apps[name]
		b[Rx] += a[Rx]
		b[Tx] += a[Tx]
		apps[name] = b
	}
	return procs, apps
}

func (t *tracker) read(pid int, dt float64, first bool) {
	dir := t.dir + "/" + strconv.Itoa(pid)
	b, err := os.ReadFile(dir + "/stat")
	if err != nil {
		return // it ended
	}
	st, ok := parseStat(b)
	if !ok {
		return
	}
	p := t.procs[pid]
	fresh := p == nil || p.startTick != st.start
	if fresh {
		p = &tracked{Proc: Proc{PID: pid, Start: t.boot + int64(st.start/ticks)}, startTick: st.start}
		var fi syscall.Stat_t
		if syscall.Stat(dir, &fi) == nil {
			p.User, p.mine = t.userName(fi.Uid), t.uid == 0 || fi.Uid == t.uid
		}
		t.procs[pid] = p
	}
	p.look, p.PPID, p.State, p.Threads = t.looks, st.ppid, st.state, st.threads
	// A process takes its real command line a moment after it starts.
	if p.comm != st.comm || (p.named < 3 && p.named >= 0) {
		p.comm = st.comm
		p.named++
		if st.ppid == 2 || pid == 2 {
			p.Name, p.Cmd = "kernel", "["+st.comm+"]"
		} else {
			raw, _ := os.ReadFile(dir + "/cmdline")
			args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
			p.Name, p.Cmd = appName(st.comm, args), strings.Join(args, " ")
			if p.Cmd == "" {
				p.Cmd = st.comm
			}
			if len(p.Cmd) > 400 {
				p.Cmd = strings.ToValidUTF8(p.Cmd[:400], "") + "…"
			}
		}
	}
	p.Mem = ownMem(readText(dir + "/statm"))
	if p.Name != "kernel" && (fresh || (pid+t.looks)%8 == 0) { // it moves slowly and costs the most to read
		p.Swap = fields(readText(dir + "/status"))["VmSwap"] * 1024
	}
	rd, wr := p.readWas, p.writeWas
	if p.mine {
		if io := fields(readText(dir + "/io")); len(io) > 0 {
			rd, wr = io["read_bytes"], io["write_bytes"]
		}
	}
	if fresh && first {
		p.cpuWas, p.kidsWas, p.readWas, p.writeWas = st.cpu, st.kids, rd, wr
	}
	p.CPU = (max(0, st.cpu-p.cpuWas) + max(0, st.kids-p.kidsWas)) / dt
	p.Read, p.Write = max(0, rd-p.readWas)/dt, max(0, wr-p.writeWas)/dt
	p.cpuWas, p.kidsWas, p.readWas, p.writeWas = st.cpu, st.kids, rd, wr
}
