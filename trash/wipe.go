package trash

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	atRemoveDir = 0x200 // AT_REMOVEDIR, private in the syscall package
	openDir     = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_CLOEXEC
	// A directory can still hold entries after a full pass: another program
	// added some, or readdir skipped a few while the directory shrank.
	maxPasses = 5
)

// Delete removes path permanently, a directory with all it holds, and adds 1
// to removed for every entry that is gone, so a caller can show progress. An
// error means some of it may remain; one failure does not stop the rest.
//
// Directories are emptied in parallel. Everything below path is opened
// relative to its parent and never through a symlink, so a link swapped in
// halfway cannot redirect the delete.
func Delete(path string, removed *atomic.Int64) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	dir, name := filepath.Split(path)
	parent, err := syscall.Open(dir, openDir, 0)
	if err != nil {
		return &fs.PathError{Op: "open", Path: dir, Err: err}
	}
	defer syscall.Close(parent)
	w := &wiper{removed: removed, slots: make(chan struct{}, 2*runtime.NumCPU())}
	if fi.IsDir() {
		w.dir(parent, name, path)
	} else if err := unlinkat(parent, name, 0); err != nil {
		w.fail("unlink", path, err)
	} else {
		removed.Add(1)
	}
	return w.err
}

type wiper struct {
	removed *atomic.Int64
	slots   chan struct{} // one per extra goroutine
	mu      sync.Mutex
	err     error // the first failure
}

func (w *wiper) fail(op, path string, err error) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err == nil {
		w.err = &fs.PathError{Op: op, Path: path, Err: err}
	}
	return false
}

// dir empties and removes one directory; false means something stayed.
func (w *wiper) dir(parent int, name, path string) bool {
	fd, openErr := syscall.Openat(parent, name, openDir|syscall.O_NOFOLLOW, 0)
	if openErr == nil {
		defer syscall.Close(fd)
	}
	for pass := 1; ; pass++ {
		if openErr == nil && !w.entries(fd, path) {
			return false
		}
		err := unlinkat(parent, name, atRemoveDir)
		switch {
		case err == nil:
			w.removed.Add(1)
			return true
		case err == syscall.ENOENT:
			return true
		case openErr != nil: // unreadable and not empty
			return w.fail("open", path, openErr)
		case err != syscall.ENOTEMPTY || pass == maxPasses:
			return w.fail("rmdir", path, err)
		}
		if _, err := syscall.Seek(fd, 0, 0); err != nil {
			return w.fail("seek", path, err)
		}
	}
}

// entries unlinks the files in fd, then empties its directories, on a new
// goroutine while a slot is free.
func (w *wiper) entries(fd int, path string) bool {
	dirs, ok := w.files(fd, path)
	var failed atomic.Bool
	var wg sync.WaitGroup
	for _, name := range dirs {
		sub := func() {
			if !w.dir(fd, name, filepath.Join(path, name)) {
				failed.Store(true)
			}
		}
		select {
		case w.slots <- struct{}{}:
			wg.Go(func() { defer func() { <-w.slots }(); sub() })
		default:
			sub()
		}
	}
	wg.Wait()
	return ok && !failed.Load()
}

var direntBufs = sync.Pool{New: func() any { return new([64 << 10]byte) }}

// files unlinks everything in fd that is not a directory and returns the
// names of the directories.
func (w *wiper) files(fd int, path string) (dirs []string, ok bool) {
	arr := direntBufs.Get().(*[64 << 10]byte)
	defer direntBufs.Put(arr)
	buf := arr[:]
	ok = true
	for {
		nb, err := syscall.Getdents(fd, buf)
		if err != nil {
			return dirs, w.fail("readdir", path, err)
		}
		if nb <= 0 {
			return dirs, ok
		}
		for off := 0; off < nb; {
			reclen := int(*(*uint16)(unsafe.Pointer(&buf[off+16])))
			typ, raw := buf[off+18], buf[off+19:off+reclen]
			off += reclen
			if i := bytes.IndexByte(raw, 0); i >= 0 {
				raw = raw[:i]
			}
			name := string(raw)
			if name == "." || name == ".." {
				continue
			}
			if typ == syscall.DT_DIR {
				dirs = append(dirs, name)
				continue
			}
			switch err := unlinkat(fd, name, 0); err {
			case nil:
				w.removed.Add(1)
			case syscall.ENOENT:
			case syscall.EISDIR: // the filesystem does not report types
				dirs = append(dirs, name)
			default:
				ok = w.fail("unlink", filepath.Join(path, name), err)
			}
		}
	}
}

// unlinkat is raw because syscall.Unlinkat takes no flags on Linux.
func unlinkat(dirfd int, name string, flags int) error {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_UNLINKAT, uintptr(dirfd), uintptr(unsafe.Pointer(p)), uintptr(flags)); e != 0 {
		return e
	}
	return nil
}
