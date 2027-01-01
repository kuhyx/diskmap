package pc

import (
	"math"
	"strings"
	"testing"
)

const atopHead = " pc 1000600 2027/01/01 00:10:00 600 "

func atopText(lines ...string) string {
	out := ""
	for _, l := range lines {
		label, rest, ok := strings.Cut(l, " ")
		if ok {
			l = label + atopHead + rest
		}
		out += l + "\n"
	}
	return out
}

func TestParseAtop(t *testing.T) {
	in := "RESET\n" + atopText("CPU 100 2 1 1 0 1 0 0 0 0 0", "SEP",
		"CPU 100 2 3000 9000 0 108000 0 0 0 0 0",
		"cpu 100 0 3000 9000 0 48000 0 0 0 0 0", "cpu 100 1 0 0 0 60000 0 0 0 0 0",
		"DSK nvme0n1 10 1 1200000 1 120000 0 0 0 1",
		"PRG 10 (python3) S 1000 1000 10 2 0 99 (/usr/bin/python3 /opt/tool.py (x) a) 1 0 1 0 1000 1000 1000 1000 1000 1000 0 y 0",
		"PRG 11 (python3) S 1000 1000 10 1 0 99 () 1 0 1 0 1000 1000 1000 1000 1000 1000 0 n 0",
		"PRG 12 (VM Thread) E 1000 1000 12 1 0 99 () 1 0 1 0 0 0 0 0 0 0 0 y 0",
		"PRC 10 (python3) S 100 5000 1000 0 120 0 0 1 0 10 y 0",
		"PRC 11 (python3) S 100 5000 1000 0 120 0 0 1 0 10 n 0",
		"PRC 12 (VM Thread) E 100 3000 0 0 0 0 0 1 0 12 y 0",
		"PRM 10 (python3) S 4096 9 2000 0 0 0 0 0 0 0 0 300 10 y 0",
		"PRD 10 (python3) S n y 5 9999999 5 60000 0 10 n y",
		"SEP")
	var rows []Row
	if err := parseAtop(strings.NewReader(in), func(string) float64 { return 0.5 }, func(r Row) { rows = append(rows, r) }); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 { // the block after RESET counts since the boot
		t.Fatalf("%d rows", len(rows))
	}
	r := rows[0]
	if r.T != 1000000 || r.D != 600 || len(r.C) != 2 || r.S["cpu"][0] != 10 {
		t.Errorf("row %+v", r)
	}
	near := func(what string, got, want float64) {
		if math.Abs(got-want) > 1e-6*math.Max(1, want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	tool := r.A["tool.py"]
	near("cpu", tool[CPU], 0.1)
	near("mem", tool[Mem], 1000*1024)
	near("swap", tool[Swap], 300*1024)
	near("read, no more than the disk did", tool[Read], 1200000*512/600)
	near("write", tool[Write], 60000*512/600)
	near("procs", tool[Procs], 1)
	near("ended java", r.A["java"][CPU], 0.05)
	near("rest", r.A[Untraced][CPU], 0.05)
}

func TestAppName(t *testing.T) {
	for _, c := range []struct{ comm, cmd, want string }{
		{"python3", "/usr/bin/python3 -m anki.syncserver", "anki.syncserver"},
		{"python3", "/usr/bin/python3 /opt/foo/main.py --x", "foo/main.py"},
		{"bash", "bash -c sleep", "bash"},
		{"chrome", "/opt/chromium/chromium --type=renderer", "chromium"},
		{"postgres", "postgres: writer", "postgres"},
		{"java", "java -cp /a/b.jar com.x.Main", "com.x.Main"},
		{"kthreadd", "", "kthreadd"},
	} {
		if got := appName(c.comm, strings.Fields(c.cmd)); got != c.want {
			t.Errorf("%q: %q, want %q", c.cmd, got, c.want)
		}
	}
}

func TestAtopProgramsFitTheCPU(t *testing.T) {
	// It ran for days, and atop books all of it on the look at which it ended.
	in := atopText("CPU 100 2 3000 9000 0 108000 0 0 0 0 0",
		"cpu 100 0 3000 9000 0 48000 0 0 0 0 0", "cpu 100 1 0 0 0 60000 0 0 0 0 0",
		"PRC 10 (relay) E 100 9000000 1000 0 120 0 0 1 0 10 y 0", "SEP")
	if err := parseAtop(strings.NewReader(in), func(string) float64 { return 0.5 }, func(r Row) {
		if a := r.A["relay"]; math.Abs(a[CPU]-0.2) > 1e-6 || a[CPUPeak] != a[CPU] {
			t.Errorf("%v cores, peak %v", a[CPU], a[CPUPeak])
		}
	}); err != nil {
		t.Fatal(err)
	}
}
