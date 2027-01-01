package pc

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// files lists the files of a tier, oldest first; own leaves the imports out.
func (s *Store) files(t tier, own bool) []string {
	all, _ := filepath.Glob(filepath.Join(s.dir, t.name, "*.jsonl*"))
	sort.Strings(all)
	out := all[:0]
	for _, f := range all {
		if !own || filepath.Base(f)[10] == '.' {
			out = append(out, f)
		}
	}
	return out
}

// read calls each for the rows of a tier that touch [from, to).
func (s *Store) read(t tier, from, to int64, own bool, each func(Row)) {
	first, last := dayName(from-t.step), dayName(to)
	for _, path := range s.files(t, own) {
		if d := filepath.Base(path)[:10]; d < first || d > last {
			continue
		}
		readRows(path, func(r Row) {
			if r.T < to && r.T+t.step > from {
				each(r)
			}
		})
	}
}

// readRows skips a line it cannot read: the last one of a file may be cut off
// by a power loss.
func readRows(path string, each func(Row)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	var in io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		z, err := gzip.NewReader(f)
		if err != nil {
			return
		}
		in = z
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var r Row
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.D > 0 {
			each(r)
		}
	}
}

// span is the time of the first and last row of a tier; own leaves the
// imports out.
func (s *Store) span(t tier, own bool) (first, last int64) {
	files := s.files(t, own)
	first = math.MaxInt64
	for i, f := range files {
		if d := filepath.Base(f)[:10]; i > 0 && d > filepath.Base(files[0])[:10] && d < filepath.Base(files[len(files)-1])[:10] {
			continue
		}
		readRows(f, func(r Row) { first, last = min(first, r.T), max(last, r.T+t.step) })
	}
	if last == 0 {
		first = 0
	}
	return first, last
}
