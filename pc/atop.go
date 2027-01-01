package pc

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// AtopFiles lists atop's own logs, oldest first. atop also counts processes
// that ended between two looks, so its past is a good one to have.
func AtopFiles() []string {
	files, _ := filepath.Glob("/var/log/atop/atop_2*")
	sort.Strings(files)
	return files
}

// ImportAtop reads one log up to the time until. share is the part of a
// program's resident memory that is its own: atop stores only the whole, so
// the memory it gives is an estimate.
func (s *Store) ImportAtop(path string, until int64, share func(name string) float64) error {
	cmd := exec.Command("atop", "-r", path, "-P", "CPU,cpu,DSK,PRG,PRC,PRM,PRD")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var rows []Row
	bad := parseAtop(out, share, func(r Row) {
		if r.T+int64(r.D) <= until {
			rows = append(rows, r)
		}
	})
	if bad != nil {
		_ = cmd.Process.Kill()
	}
	if err := cmd.Wait(); err != nil || bad != nil {
		return fmt.Errorf("atop -r %s: %w", path, max2(bad, err))
	}
	for _, t := range tiers[2:] {
		if err := s.importRows(t, filepath.Base(path), rows); err != nil {
			return err
		}
	}
	return nil
}

// hasAtop tells whether a log was read after atop last wrote to it. The hours
// are written last, so they stand for the whole import.
func (s *Store) hasAtop(path string) bool {
	log, err := os.Stat(path)
	if err != nil {
		return false
	}
	done, _ := filepath.Glob(filepath.Join(s.dir, tiers[len(tiers)-1].name, "*-"+filepath.Base(path)+".jsonl.gz"))
	for _, f := range done {
		if info, err := os.Stat(f); err != nil || info.ModTime().Before(log.ModTime()) {
			return false
		}
	}
	return len(done) > 0
}

func max2(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// importRows writes rows of any length as the rows of one tier. A log runs
// from midnight to midnight here but a file by UTC, so the source must tell
// two logs that share a day apart.
func (s *Store) importRows(t tier, source string, rows []Row) error {
	sums, days := map[int64]*acc{}, map[string][]Row{}
	for _, r := range rows {
		spread(r, int64(r.D), t.step, func(at int64, part Row) {
			if sums[at] == nil {
				sums[at] = newAcc()
			}
			sums[at].add(part)
		})
	}
	for at, a := range sums {
		days[dayName(at)] = append(days[dayName(at)], a.row(at))
	}
	for name, list := range days {
		sort.Slice(list, func(i, j int) bool { return list[i].T < list[j].T })
		if err := s.writeDay(t, name, source, list); err != nil {
			return err
		}
	}
	return nil
}

// atopBlock is one look of atop while its lines come in.
type atopBlock struct {
	row   Row
	names map[string]string // pid and short name -> program
	skip  bool

	read, write float64 // of the disks, bytes per second
}

func newBlock() *atopBlock {
	return &atopBlock{row: Row{S: map[string]Stat{}, A: map[string]App{}}, names: map[string]string{}}
}

func parseAtop(in io.Reader, share func(string) float64, each func(Row)) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	b := newBlock()
	for sc.Scan() {
		switch line := sc.Text(); line {
		case "RESET": // the next block counts since the boot, not since a look
			b.skip = true
		case "SEP":
			if !b.skip && b.row.D > 0 {
				each(b.done())
			}
			b = newBlock()
		default:
			if !b.skip {
				b.line(line, share)
			}
		}
	}
	return sc.Err()
}

func (b *atopBlock) done() Row {
	capTo(b.row.A, Read, b.read)
	capTo(b.row.A, Write, b.write)
	// atop can book all a program ever did on the look at which it ended.
	all := b.row.S["cpu"][0] / 100 * float64(len(b.row.C))
	capTo(b.row.A, CPU, all)
	busy := all - sum(b.row.A, CPU)
	b.row.A[Untraced] = App{CPU: max(0, busy), CPUPeak: max(0, busy)}
	return b.row
}

var (
	afterName = regexp.MustCompile(`\) [A-Z] `)
	afterCmd  = regexp.MustCompile(`\) -?\d+ \d+ \d+ \d+ \d+ `)
)

var atopLabels = map[string]bool{"CPU": true, "cpu": true, "DSK": true, "PRG": true, "PRC": true, "PRM": true, "PRD": true}

func (b *atopBlock) line(line string, share func(string) float64) {
	f := strings.SplitN(line, " ", 7) // label host epoch date time interval rest
	if len(f) < 7 || !atopLabels[f[0]] || num(f[5]) <= 0 {
		return // part of a command line with a line break in it
	}
	if b.row.D == 0 {
		b.row.D = num(f[5])
		b.row.T = int64(num(f[2]) - b.row.D)
	}
	v := strings.Fields(f[6])
	switch {
	case f[0] == "DSK" && len(v) > 5:
		b.read += num(v[3]) * 512 / b.row.D
		b.write += num(v[5]) * 512 / b.row.D
		return
	case f[0] != "CPU" && f[0] != "cpu":
		b.process(f[0], f[6], share)
		return
	}
	if len(v) < 10 {
		return
	}
	c := coreTimes{user: num(v[3]) + num(v[4]), system: num(v[2]), idle: num(v[5]), iowait: num(v[6]), irq: num(v[7]) + num(v[8]) + num(v[9])}
	load := 0.0
	if c.total() > 0 {
		load = 100 * c.busy() / c.total()
	}
	if f[0] == "CPU" {
		b.row.S["cpu"] = Stat{load, load}
	} else {
		b.row.C = append(b.row.C, load)
	}
}

// process reads "pid (name) state fields...". A thread's line is left out: the
// line of its process has its time already.
func (b *atopBlock) process(label, rest string, share func(string) float64) {
	pid, rest, _ := strings.Cut(rest, " ")
	end := afterName.FindStringIndex(rest)
	if end == nil || rest[0] != '(' {
		return
	}
	comm, state, rest := rest[1:end[0]], rest[end[1]-2], rest[end[1]:]
	id := pid + " " + comm
	v := strings.Fields(rest)
	if label == "PRG" {
		if name := atopName(comm, rest); name != "" {
			b.names[id] = name
		}
		return
	}
	proc := map[string]int{"PRC": 11, "PRM": 14, "PRD": 10}[label] - 1
	if proc < 0 || len(v) <= proc || v[proc] != "y" {
		return
	}
	name := b.names[id]
	if name == "" {
		name = endedName(comm)
	}
	a := b.row.A[name]
	switch label {
	case "PRC":
		a[CPU] += (num(v[1]) + num(v[2])) / num(v[0]) / b.row.D
		a[CPUPeak] = a[CPU]
		if state != 'E' {
			a[Procs]++
		}
	case "PRM":
		if state != 'E' {
			a[Mem] += num(v[2]) * 1024 * share(name)
			a[MemPeak] = a[Mem]
			a[Swap] += num(v[11]) * 1024
		}
	case "PRD":
		a[Read] += num(v[3]) * 512 / b.row.D
		a[Write] += num(v[5]) * 512 / b.row.D
	}
	b.row.A[name] = a
}
