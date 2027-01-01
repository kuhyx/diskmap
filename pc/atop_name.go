package pc

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// atopName finds the program in "ruid rgid tgid nthr exit start (command) ppid
// ... y ...": "" for a thread, "kernel" for a thread of the kernel.
func atopName(comm, rest string) string {
	open := strings.IndexByte(rest, '(')
	if open < 0 {
		return ""
	}
	end := afterCmd.FindStringIndex(rest[open:])
	if end == nil {
		return ""
	}
	cmd, after := rest[open+1:open+end[0]], strings.Fields(rest[open+end[0]+1:])
	if len(after) < 12 || after[11] != "y" {
		return ""
	}
	if after[0] == "2" || comm == "kthreadd" {
		return "kernel"
	}
	if cmd == "" {
		return endedName(comm)
	}
	return appName(comm, strings.Fields(cmd))
}

var javaThread = regexp.MustCompile(`^(VM Thread|C[12] CompilerThre|GC Thread|G1 |ForkJoinPool|DefaultDispatch|DestroyJavaVM)`)

// endedName names a process that ended between two looks: the kernel kept only
// the name of its last thread.
func endedName(comm string) string {
	switch {
	case javaThread.MatchString(comm):
		return "java"
	case strings.HasPrefix(comm, "dart:") || comm == "DartWorker":
		return "dart"
	}
	return comm
}

// OwnShare finds how much of its resident memory each running program has to
// itself, to read atop's numbers with. Programs that are not running now get
// the share of all of them together.
func OwnShare(proc string) func(name string) float64 {
	type pair struct{ own, all float64 }
	apps, total := map[string]pair{}, pair{}
	dirs, _ := filepath.Glob(filepath.Join(proc, "[0-9]*"))
	for _, dir := range dirs {
		if _, err := strconv.Atoi(filepath.Base(dir)); err != nil {
			continue
		}
		statm := strings.Fields(readText(dir + "/statm"))
		if len(statm) < 3 || num(statm[1]) == 0 {
			continue
		}
		args := strings.Split(readText(dir+"/cmdline"), "\x00")
		name := appName(readText(dir+"/comm"), args)
		own, all := max(0, num(statm[1])-num(statm[2])), num(statm[1])
		p := apps[name]
		apps[name] = pair{p.own + own, p.all + all}
		total = pair{total.own + own, total.all + all}
	}
	return func(name string) float64 {
		if p := apps[name]; p.all > 0 {
			return p.own / p.all
		}
		if total.all > 0 {
			return total.own / total.all
		}
		return 0.5
	}
}
