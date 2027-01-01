package pc

import (
	"math"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Untraced is the program name for work that no process here accounts for:
// processes that ended between two looks, disk use of other users' programs,
// and network traffic that is not TCP or belongs to a container.
const Untraced = "?"

// Sample is one look at the PC: a row, and the processes as they are now.
type Sample struct {
	Row
	MHz   []float64 `json:"mhz,omitempty"`
	Procs []Proc    `json:"procs"`
}

// Sampler measures. All rates are against the look before.
type Sampler struct {
	proc, sys string
	sensors   []sensor
	gpu       *gpu
	nics      map[string]bool
	disks     map[string]bool
	mhz       []string
	energy    string
	watts     func() (float64, bool) // stands in when energy cannot be read

	last     time.Time
	cpu      cpuStat
	diskWas  map[string]devCounters
	netWas   map[string]devCounters
	psiWas   map[string]float64
	countWas map[string]float64
	energyUJ float64
	tracker
}

// NewSampler finds the hardware and takes the first look.
func NewSampler() *Sampler {
	s := &Sampler{proc: "/proc", sys: "/sys", watts: netdataWatts}
	s.sensors, s.gpu = findSensors(s.sys), findGPU(s.sys, "/dev")
	s.nics, s.disks = realDevices(s.sys, "class/net"), realDevices(s.sys, "block")
	s.mhz, _ = filepath.Glob(filepath.Join(s.sys, "devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq"))
	s.energy = filepath.Join(s.sys, "class/powercap/intel-rapl:0/energy_uj")
	s.tracker = newTracker(s.proc)
	s.Next()
	return s
}

func (s *Sampler) text(name string) string { return readText(filepath.Join(s.proc, name)) }

// Next takes a look. The result covers the time since the last one.
func (s *Sampler) Next() Sample {
	now := time.Now()
	dt := now.Sub(s.last).Seconds()
	first := s.last.IsZero()
	s.last = now
	n := map[string]float64{}
	cores := s.cpuLoad(n)
	s.memory(n)
	s.counters(n, dt)
	s.devices(n, dt)
	s.stalls(n, dt)
	s.gpuUse = nil
	if s.gpu != nil && s.gpu.feed.path != "" && s.gpu.feed.next() {
		s.gpuUse = s.gpu.feed.use
	}
	s.hardware(n, dt)
	procs, apps := s.look(dt, first)
	if !first {
		capTo(apps, CPU, n["cpu"]/100*float64(len(cores)))
		capTo(apps, Read, n["disk.read"])
		capTo(apps, Write, n["disk.write"])
		untraced := App{
			CPU:  max(0, n["cpu"]/100*float64(len(cores))-sum(apps, CPU)),
			Read: max(0, n["disk.read"]-sum(apps, Read)), Write: max(0, n["disk.write"]-sum(apps, Write)),
			Rx: max(0, n["net.rx"]-sum(apps, Rx)), Tx: max(0, n["net.tx"]-sum(apps, Tx)),
		}
		untraced[CPUPeak] = untraced[CPU]
		apps[Untraced] = untraced
	}
	out := Sample{Row: Row{T: now.Unix(), D: dt, S: map[string]Stat{}, C: cores, A: apps}, Procs: procs}
	if first {
		out.D = 0
	}
	for k, v := range n {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			out.S[k] = Stat{v, v}
		}
	}
	for _, f := range s.mhz {
		if v, ok := readNum(f); ok {
			out.MHz = append(out.MHz, v/1000)
		}
	}
	if len(out.MHz) > 0 {
		var all float64
		for _, v := range out.MHz {
			all += v
		}
		v := all / float64(len(out.MHz))
		out.S["cpu.mhz"] = Stat{v, v}
	}
	return out
}

func sum(apps map[string]App, field int) (v float64) {
	for _, a := range apps {
		v += a[field]
	}
	return v
}

func (s *Sampler) cpuLoad(n map[string]float64) []float64 {
	was, is := s.cpu, parseCPU(s.text("stat"))
	s.cpu = is
	share := func(part func(coreTimes) float64, a, b coreTimes) float64 {
		d := b.total() - a.total()
		if d <= 0 {
			return 0
		}
		return min(100, max(0, 100*(part(b)-part(a))/d))
	}
	n["cpu"] = share(coreTimes.busy, was.all, is.all)
	n["cpu.user"] = share(func(c coreTimes) float64 { return c.user }, was.all, is.all)
	n["cpu.system"] = share(func(c coreTimes) float64 { return c.system }, was.all, is.all)
	n["cpu.irq"] = share(func(c coreTimes) float64 { return c.irq }, was.all, is.all)
	n["cpu.iowait"] = share(func(c coreTimes) float64 { return c.iowait }, was.all, is.all)
	n["procs.running"], n["procs.blocked"] = is.count["procs_running"], is.count["procs_blocked"]
	cores := make([]float64, len(is.cores))
	for i := range cores {
		if i < len(was.cores) {
			cores[i] = share(coreTimes.busy, was.cores[i], is.cores[i])
		}
	}
	return cores
}

func (s *Sampler) memory(n map[string]float64) {
	m := fields(s.text("meminfo"))
	kb := func(key string) float64 { return m[key] * 1024 }
	n["mem.size"], n["mem.free"] = kb("MemTotal"), kb("MemFree")
	n["mem.used"] = kb("MemTotal") - kb("MemAvailable")
	n["mem.cache"] = kb("Cached") + kb("Buffers") + kb("SReclaimable") - kb("Shmem")
	n["mem.shared"], n["mem.kernel"] = kb("Shmem"), kb("SUnreclaim")+kb("KernelStack")+kb("PageTables")
	n["mem.dirty"] = kb("Dirty") + kb("Writeback")
	n["swap.size"], n["swap.used"] = kb("SwapTotal"), kb("SwapTotal")-kb("SwapFree")
	var fs syscall.Statfs_t
	if syscall.Statfs("/", &fs) == nil {
		n["space.size"] = float64(fs.Blocks) * float64(fs.Bsize)
		n["space.used"] = float64(fs.Blocks-fs.Bfree) * float64(fs.Bsize)
	}
}

// maxRPM drops what a fan chip makes up now and then: 120000 turns a minute.
const maxRPM = 15000

func (s *Sampler) hardware(n map[string]float64, dt float64) {
	for _, x := range s.sensors {
		if v, ok := readNum(x.path); ok && (v > 0 || x.key[:4] == "fan:") && (x.key[:4] != "fan:" || v < maxRPM) {
			n[x.key] = v * x.scale
		}
	}
	s.gpu.read(n)
	if uj, ok := readNum(s.energy); ok {
		if s.energyUJ > 0 && uj >= s.energyUJ {
			n["cpu.watt"] = (uj - s.energyUJ) / 1e6 / dt
		}
		s.energyUJ = uj
	} else if os.IsPermission(permission(s.energy)) && s.watts != nil {
		if w, ok := s.watts(); ok {
			n["cpu.watt"] = w
		}
	}
}

func permission(path string) error {
	f, err := os.Open(path)
	if err == nil {
		f.Close()
	}
	return err
}
