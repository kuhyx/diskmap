package scan

import (
	"math"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

func nowMillis() int64 { return time.Now().UnixMilli() }

func (n *node) path() string {
	if n.parent == nil {
		return ""
	}
	if n.parent.parent == nil {
		return n.name // a root keeps its absolute path as name
	}
	return joinPath(n.parent.path(), n.name)
}

func (t *Tree) entry(n *node, fi int) *Entry {
	if fi >= 0 {
		f := n.files[fi]
		name := n.fileName(f)
		return &Entry{Name: name, Path: joinPath(n.path(), name), Size: f.size, Count: 1, dir: n, file: fi}
	}
	return &Entry{Name: n.name, Path: n.path(), Size: n.size, Count: n.count, IsDir: true, Err: n.err, Mount: n.mount, dir: n, file: -1}
}

// Roots returns the absolute paths that were actually scanned.
func (t *Tree) Roots() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]string, len(t.top.dirs))
	for i, d := range t.top.dirs {
		out[i] = d.name
	}
	return out
}

// Root returns the scanned root that contains path, or "".
func (t *Tree) Root(path string) string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if r := t.rootFor(filepath.Clean(path)); r != nil {
		return r.name
	}
	return ""
}

func (t *Tree) rootFor(path string) *node {
	var best *node
	for _, r := range t.top.dirs {
		if (path == r.name || under(path, r.name)) && (best == nil || len(r.name) > len(best.name)) {
			best = r
		}
	}
	return best
}

// Lookup finds the entry at an absolute path; "" is the virtual top.
func (t *Tree) Lookup(path string) *Entry {
	t.mu.RLock()
	defer t.mu.RUnlock()
	n, fi := t.find(path)
	if n == nil {
		return nil
	}
	return t.entry(n, fi)
}

func (t *Tree) find(path string) (*node, int) {
	if path == "" {
		return t.top, -1
	}
	path = filepath.Clean(path)
	n := t.rootFor(path)
	if n == nil {
		return nil, -1
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(path, n.name), "/")
	if rest == "" {
		return n, -1
	}
	parts := strings.Split(rest, "/")
	for i, p := range parts {
		var next *node
		for _, d := range n.dirs {
			if d.name == p {
				next = d
				break
			}
		}
		if next != nil {
			n = next
			continue
		}
		if i == len(parts)-1 {
			for fi, f := range n.files {
				if n.fileName(f) == p {
					return n, fi
				}
			}
		}
		return nil, -1
	}
	return n, -1
}

// Children lists a directory's dirs and files, biggest first.
func (t *Tree) Children(e *Entry) []*Entry {
	kids, _, _ := t.Biggest(e, 0, math.MaxInt)
	return kids
}

// Biggest lists at most limit children of at least minSize bytes, biggest
// first, and counts and sums up the ones it leaves out.
func (t *Tree) Biggest(e *Entry, minSize int64, limit int) (kids []*Entry, more int, moreSize int64) {
	if e == nil || !e.IsDir {
		return nil, 0, 0
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	n := e.dir
	// Sorted as small values first: a folder can hold a million files, and
	// making an Entry for each one that is then left out is slow.
	type child struct {
		size int64
		name string
		dir  *node
		file int
	}
	all := make([]child, 0, len(n.dirs))
	add := func(c child) {
		if c.size < minSize {
			more++
			moreSize += c.size
			return
		}
		all = append(all, c)
	}
	for _, d := range n.dirs {
		add(child{d.size, d.name, d, -1})
	}
	for i, f := range n.files {
		if f.size < minSize {
			more++
			moreSize += f.size
			continue
		}
		add(child{f.size, n.fileName(f), n, i})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].size != all[j].size {
			return all[i].size > all[j].size
		}
		return all[i].name < all[j].name
	})
	if len(all) > limit {
		for _, c := range all[limit:] {
			more++
			moreSize += c.size
		}
		all = all[:limit]
	}
	kids = make([]*Entry, len(all))
	for i, c := range all {
		kids[i] = t.entry(c.dir, c.file)
	}
	return kids, more, moreSize
}

// ChainEnd follows e down for as long as one subfolder holds over 95% of its
// folder and returns the last one, or nil when e has no such subfolder.
func (t *Tree) ChainEnd(e *Entry) *Entry {
	if e == nil || !e.IsDir {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	end := e.dir
	for next := end; next != nil; {
		end, next = next, nil
		for _, d := range end.dirs {
			if !d.mount && d.size > end.size/100*95+end.size%100*95/100 {
				next = d
				break
			}
		}
	}
	if end == e.dir {
		return nil
	}
	return t.entry(end, -1)
}

// Totals returns the files and bytes in the tree now, so without what was
// deleted since the scan.
func (t *Tree) Totals() (files, bytes int64) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.top.nfiles, t.top.size
}

// grow adds to the totals of n and every folder above it.
func (n *node) grow(size, count, files int64) {
	for p := n; p != nil; p = p.parent {
		p.size += size
		p.count += count
		p.nfiles += files
	}
}

// Detached is an entry taken out of the tree while its delete runs.
type Detached struct {
	Count int64 // entries it holds, itself included

	path  string
	dir   *node // nil for a file
	size  int64
	files int64
}

// Detach drops the entry at path and subtracts its size from every ancestor.
// It returns nil when path is not in the tree.
func (t *Tree) Detach(path string) *Detached {
	t.mu.Lock()
	defer t.mu.Unlock()
	n, fi := t.find(path)
	if n == nil || (fi < 0 && n.parent == nil) {
		return nil
	}
	d := &Detached{path: filepath.Clean(path), Count: 1, files: 1}
	if fi >= 0 {
		d.size = n.files[fi].size
	} else {
		d.dir, d.size, d.Count, d.files = n, n.size, n.count, n.nfiles
	}
	t.removeLocked(n, fi)
	return d
}

// Restore puts a detached entry back as it was; Refresh then brings it up to
// date. It does nothing when the parent is gone or was read again since.
func (t *Tree) Restore(d *Detached) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n, _ := t.find(d.path); n != nil {
		return
	}
	parent, fi := t.find(filepath.Dir(d.path))
	if parent == nil || fi >= 0 {
		return
	}
	if d.dir != nil {
		d.dir.parent = parent
		parent.dirs = append(parent.dirs, d.dir)
	} else {
		name := filepath.Base(d.path)
		parent.files = append(parent.files, file{off: uint32(len(parent.names)), n: uint32(len(name)), size: d.size})
		parent.names = append(parent.names, name...)
	}
	parent.grow(d.size, d.Count, d.files)
}

func (t *Tree) removeLocked(n *node, fi int) {
	if fi >= 0 {
		size := n.files[fi].size
		n.files = append(n.files[:fi], n.files[fi+1:]...)
		n.grow(-size, -1, -1)
	} else {
		parent := n.parent
		if parent == nil {
			return
		}
		for i, d := range parent.dirs {
			if d == n {
				parent.dirs = append(parent.dirs[:i], parent.dirs[i+1:]...)
				break
			}
		}
		parent.grow(-n.size, -n.count, -n.nfiles)
	}
}

// Refresh re-reads path from disk after a delete attempt: a gone path is
// removed, a partly removed directory is rescanned and swapped in.
func (t *Tree) Refresh(path string) {
	path = filepath.Clean(path)
	var st syscall.Stat_t
	gone := syscall.Lstat(path, &st) != nil
	var fresh *node
	if !gone && st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		opts := t.opts
		opts.Roots = []string{path}
		sub := Scan(opts)
		if len(sub.top.dirs) == 1 {
			fresh = sub.top.dirs[0]
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n, fi := t.find(path)
	if n == nil {
		return
	}
	if gone {
		t.removeLocked(n, fi)
		return
	}
	if fi >= 0 {
		delta := st.Blocks*512 - n.files[fi].size
		n.files[fi].size += delta
		n.grow(delta, 0, 0)
		return
	}
	if fresh == nil || n.parent == nil {
		return
	}
	n.grow(fresh.size-n.size, fresh.count-n.count, fresh.nfiles-n.nfiles)
	n.dirs, n.files, n.names, n.err = fresh.dirs, fresh.files, fresh.names, fresh.err
	for _, d := range n.dirs {
		d.parent = n
	}
}
