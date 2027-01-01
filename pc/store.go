package pc

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// A tier is one resolution of the history. Fine rows are dropped early, the
// hours stay for good: about 4 MB a year.
type tier struct {
	name string
	step int64 // seconds
	keep int64 // days, 0 = for good
}

var tiers = []tier{{"10s", 10, 2}, {"1m", 60, 30}, {"15m", 900, 180}, {"1h", 3600, 0}}

// keepApps is how many programs of each rank a row names.
const keepApps = 25

const day = 86400

// Store is the history on disk: one file per tier and day (UTC), a JSON row
// per line. Files of past days are gzipped.
type Store struct {
	dir  string
	lock *os.File
	acc  []*acc
	at   []int64
	day  string
}

// DefaultDir is where the history lives.
func DefaultDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "diskmap", "history")
}

// Open returns the history in dir, for reading.
func Open(dir string) *Store { return &Store{dir: dir} }

// Claim makes this process the one that writes. It is false when another one
// already does: then the history grows without this process.
func (s *Store) Claim() (bool, error) {
	if s.lock != nil {
		return true, nil
	}
	for _, t := range tiers {
		if err := os.MkdirAll(filepath.Join(s.dir, t.name), 0o700); err != nil {
			return false, err
		}
	}
	f, err := os.OpenFile(filepath.Join(s.dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return false, nil
		}
		return false, err
	}
	s.lock, s.acc, s.at = f, make([]*acc, len(tiers)), make([]int64, len(tiers))
	return true, nil
}

// Add takes one look into every tier and writes the rows that are complete.
func (s *Store) Add(r Row) error {
	for i, t := range tiers {
		at := r.T - r.T%t.step
		if s.acc[i] != nil && s.at[i] != at {
			if err := s.write(i); err != nil {
				return err
			}
		}
		if s.acc[i] == nil {
			s.acc[i], s.at[i] = newAcc(), at
		}
		s.acc[i].add(r)
	}
	if d := dayName(r.T); d != s.day {
		s.day = d
		return s.tidy(r.T)
	}
	return nil
}

// Flush writes the rows that are still open: call it before the end.
func (s *Store) Flush() error {
	for i := range s.acc {
		if s.acc[i] != nil {
			if err := s.write(i); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) write(i int) error {
	row := s.acc[i].row(s.at[i])
	s.acc[i] = nil
	if row.D == 0 {
		return nil
	}
	b, err := json.Marshal(row.slim(keepApps))
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, tiers[i].name, dayName(row.T)+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func dayName(t int64) string { return time.Unix(t, 0).UTC().Format(time.DateOnly) }

// tidy gzips the files of past days and drops those past their time.
func (s *Store) tidy(now int64) error {
	for _, t := range tiers {
		files, _ := filepath.Glob(filepath.Join(s.dir, t.name, "*.jsonl*"))
		for _, f := range files {
			name := filepath.Base(f)
			switch {
			case t.keep > 0 && name[:10] < dayName(now-t.keep*day):
				if err := os.Remove(f); err != nil {
					return err
				}
			case name[:10] < dayName(now) && strings.HasSuffix(name, ".jsonl"):
				if err := pack(f); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func pack(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Two gzip parts in a row read as one file, so a late row can be added.
	f, err := os.OpenFile(path+".gz", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(f)
	_, err = z.Write(b)
	for _, end := range []func() error{z.Close, f.Close} {
		if e := end(); err == nil {
			err = e
		}
	}
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// writeDay replaces the import of one source for one day.
func (s *Store) writeDay(t tier, name, source string, rows []Row) error {
	path := filepath.Join(s.dir, t.name, name+"-"+source+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, r := range rows {
		if err := enc.Encode(r.slim(keepApps)); err != nil {
			f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = os.Remove(path + ".gz")
	return pack(path)
}
