package pc

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// network gives each connection's new bytes to its process. What has no
// process that may be seen goes to its user.
func (t *tracker) network(dt float64, first bool) map[string]App {
	for _, p := range t.procs {
		p.Rx, p.Tx = 0, 0
	}
	list, err := tcpSocks()
	if err != nil {
		return nil
	}
	now := make(map[uint32]sock, len(list))
	scan := time.Since(t.scanned) > time.Minute
	for _, s := range list {
		now[s.inode] = s
		if _, known := t.owner[s.inode]; !known && (t.uid == 0 || s.uid == t.uid) {
			scan = true
		}
	}
	if scan {
		t.openFiles()
	}
	strays := map[string]App{}
	for inode, s := range now {
		was, old := t.socks[inode]
		if first || (old && s.rx < was.rx) {
			continue
		}
		rx, tx := float64(s.rx-was.rx)/dt, float64(s.tx-min(s.tx, was.tx))/dt
		if p := t.procs[t.owner[inode]]; p != nil {
			p.Rx += rx
			p.Tx += tx
		} else if rx+tx > 0 {
			name := "user " + t.userName(s.uid)
			a := strays[name]
			a[Rx] += rx
			a[Tx] += tx
			strays[name] = a
		}
	}
	for inode := range t.owner {
		if _, ok := now[inode]; !ok {
			delete(t.owner, inode)
		}
	}
	for inode := range now {
		if _, ok := t.owner[inode]; !ok {
			t.owner[inode] = 0 // looked for, not found: do not look again
		}
	}
	t.socks = now
	return strays
}

// openFiles finds which process holds which socket and who has the GPU open.
func (t *tracker) openFiles() {
	t.scanned = time.Now()
	for pid, p := range t.procs {
		p.gpuFiles, p.GPUOpen = nil, false
		if !p.mine || p.Name == "kernel" || pid == os.Getpid() {
			continue
		}
		dir := filepath.Join(t.dir, strconv.Itoa(pid), "fd")
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			to, err := os.Readlink(dir + "/" + f.Name())
			if err != nil {
				continue
			}
			var inode uint32
			if strings.HasPrefix(to, "/dev/dri/") || to == "/dev/nvidiactl" {
				p.GPUOpen = true
				p.gpuFiles = append(p.gpuFiles, filepath.Join(t.dir, strconv.Itoa(pid), "fdinfo", f.Name()))
			} else if strings.HasPrefix(to, "socket:") {
				if _, err := fmt.Sscanf(to, "socket:[%d]", &inode); err == nil {
					t.owner[inode] = pid
				}
			}
		}
	}
}

func (t *tracker) graphics(p *tracked, dt float64, seen map[string]bool) {
	if t.gpuUse != nil {
		u, ok := t.gpuUse[p.PID]
		p.GPU, p.VRAM, p.GPUOpen = u.load, u.mem, p.GPUOpen || ok
		return
	}
	p.GPU, p.VRAM = 0, 0
	var busy float64
	for _, f := range p.gpuFiles {
		id, ns, vram := drmUse(readText(f))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		busy += ns
		p.VRAM += vram
	}
	if p.busyWas > 0 && busy >= p.busyWas {
		p.GPU = min(100, (busy-p.busyWas)/dt/1e7)
	}
	p.busyWas = busy
}
