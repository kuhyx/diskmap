package pc

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	interpreter = regexp.MustCompile(`^(python[0-9.]*|node|bun|deno|dart|dartvm|ruby|perl|java|dartaotruntime|bash|sh|zsh|dash|fish|uv|electron[0-9]*)$`)
	version     = regexp.MustCompile(`^[0-9][0-9._]*$`)
	plainScript = regexp.MustCompile(`^(__main__|main|index|server|cli|app|run|start|gui|bot|daemon|worker|serve|launch|install|setup)\.[a-z]+$`)
)

// appName gives the name a person knows a process by. comm is cut at 15
// letters and says "python3" for each of a hundred scripts, so the command
// line decides: the script behind an interpreter, else the program file.
func appName(comm string, args []string) string {
	if len(args) == 0 || args[0] == "" {
		return comm
	}
	first := args[0]
	// Chromium and friends write their whole command line into one argument.
	if i := strings.Index(first, " -"); i > 0 {
		first = first[:i]
	}
	// "postgres: writer", "tmux: server": a title, not a path.
	if i := strings.Index(first, ": "); i > 0 {
		first = first[:i]
	}
	// "omniroute (v16.5.3)"
	if i := strings.Index(first, " ("); i > 0 {
		first = first[:i]
	}
	base := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(strings.TrimSpace(first)), "-"), ":")
	if base == "" || base == "." || base == "/" || base == "exe" || version.MatchString(base) {
		return comm
	}
	if !interpreter.MatchString(base) {
		return base
	}
	if s := script(args[1:]); s != "" {
		return s
	}
	return base
}

// takesValue are the flags whose next word is not the script.
var takesValue = map[string]bool{"-cp": true, "-classpath": true, "--class-path": true, "-p": true, "--module-path": true, "-W": true, "-X": true}

// script finds what an interpreter runs, or "" for a shell or inline code.
func script(args []string) string {
	for i, a := range args {
		if i > 0 && takesValue[args[i-1]] {
			continue
		}
		switch {
		case a == "-c" || a == "-e" || a == "-lc" || a == "--eval" || a == "-":
			return ""
		case (a == "-m" || a == "-jar") && i+1 < len(args):
			return filepath.Base(args[i+1])
		case a == "" || strings.HasPrefix(a, "-"):
			continue
		}
		base := filepath.Base(a)
		if plainScript.MatchString(base) {
			if dir := filepath.Base(filepath.Dir(a)); dir != "." && dir != "/" {
				return dir + "/" + base
			}
		}
		return base
	}
	return ""
}
