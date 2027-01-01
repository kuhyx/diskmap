package pc

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ticks is USER_HZ, which Linux fixes at 100 on every PC it runs on.
const ticks = 100

var pageSize = float64(os.Getpagesize())

func num(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }

func readText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// readNum returns a file with one number in it.
func readNum(path string) (float64, bool) {
	v, err := strconv.ParseFloat(readText(path), 64)
	return v, err == nil
}

// procStat is the part of /proc/PID/stat that is used here.
type procStat struct {
	comm, state string
	ppid        int
	cpu         float64 // seconds since its start
	kids        float64 // seconds of its children that ended
	threads     int
	start       float64 // ticks after boot
}

func parseStat(b []byte) (procStat, bool) {
	// The name sits in brackets and may hold spaces and brackets itself.
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return procStat{}, false
	}
	f := strings.Fields(string(b[end+1:]))
	if len(f) < 20 {
		return procStat{}, false
	}
	ppid, _ := strconv.Atoi(f[1])
	threads, _ := strconv.Atoi(f[17])
	return procStat{
		comm: string(b[open+1 : end]), state: f[0], ppid: ppid,
		cpu: (num(f[11]) + num(f[12])) / ticks, kids: (num(f[13]) + num(f[14])) / ticks, threads: threads, start: num(f[19]),
	}, true
}

// ownMem is the memory only this process has: resident without shared pages,
// so that the sum over fifty browser processes means something.
func ownMem(statm string) float64 {
	f := strings.Fields(statm)
	if len(f) < 3 {
		return 0
	}
	return max(0, num(f[1])-num(f[2])) * pageSize
}

// fields reads "Name: 12 kB" or "name 12" lines into a map, as they stand.
func fields(text string) map[string]float64 {
	m := map[string]float64{}
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) >= 2 {
			m[strings.TrimSuffix(f[0], ":")] = num(f[1])
		}
	}
	return m
}

// coreTimes is the busy and the whole time of one line of /proc/stat.
type coreTimes struct{ user, system, iowait, irq, idle float64 }

func (c coreTimes) busy() float64  { return c.user + c.system + c.irq }
func (c coreTimes) total() float64 { return c.busy() + c.iowait + c.idle }

// cpuStat is /proc/stat: all cores together, each core, and the counters.
type cpuStat struct {
	all   coreTimes
	cores []coreTimes
	count map[string]float64
}

func parseCPU(text string) cpuStat {
	s := cpuStat{count: map[string]float64{}}
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if !strings.HasPrefix(f[0], "cpu") || len(f) < 9 {
			s.count[f[0]] = num(f[1])
			continue
		}
		c := coreTimes{
			user: num(f[1]) + num(f[2]), system: num(f[3]), idle: num(f[4]),
			iowait: num(f[5]), irq: num(f[6]) + num(f[7]) + num(f[8]),
		}
		if f[0] == "cpu" {
			s.all = c
		} else {
			s.cores = append(s.cores, c)
		}
	}
	return s
}

// devCounters are the running totals of one disk or network card.
type devCounters map[string]float64

// parseNet reads /proc/net/dev.
func parseNet(text string) map[string]devCounters {
	out := map[string]devCounters{}
	for line := range strings.Lines(text) {
		name, rest, ok := strings.Cut(line, ":")
		f := strings.Fields(rest)
		if !ok || len(f) < 16 {
			continue
		}
		out[strings.TrimSpace(name)] = devCounters{
			"rx": num(f[0]), "tx": num(f[8]),
			"lost": num(f[2]) + num(f[3]) + num(f[10]) + num(f[11]),
		}
	}
	return out
}

// parseDisks reads /proc/diskstats.
func parseDisks(text string) map[string]devCounters {
	out := map[string]devCounters{}
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) < 14 {
			continue
		}
		out[f[2]] = devCounters{
			"ops": num(f[3]) + num(f[7]), "read": num(f[5]) * 512, "write": num(f[9]) * 512,
			"wait": num(f[6]) + num(f[10]), "busy": num(f[12]),
		}
	}
	return out
}

// pressure reads the stall totals (microseconds) of one /proc/pressure file.
func pressure(text string) (some, full float64) {
	for line := range strings.Lines(text) {
		i := strings.LastIndex(line, "total=")
		if i < 0 {
			continue
		}
		v := num(strings.TrimSpace(line[i+6:]))
		if strings.HasPrefix(line, "some") {
			some = v
		} else {
			full = v
		}
	}
	return some, full
}

// realDevices lists the entries of a /sys class that are hardware, not a
// bridge, a loop file or a partition.
func realDevices(sys, class string) map[string]bool {
	out := map[string]bool{}
	dirs, _ := filepath.Glob(filepath.Join(sys, class, "*", "device"))
	for _, d := range dirs {
		out[filepath.Base(filepath.Dir(d))] = true
	}
	return out
}
