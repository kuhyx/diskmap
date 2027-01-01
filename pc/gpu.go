package pc

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// gpu is one graphics card and where its driver shows its numbers.
type gpu struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
	dir    string // .../card0/device
	node   string
	feed   gpuFeed
}

// findGPU takes the first card; the sensors of a second one still show up.
func findGPU(sys, dev string) *gpu {
	cards, _ := filepath.Glob(filepath.Join(sys, "class/drm/card[0-9]/device"))
	for _, dir := range cards {
		link, err := os.Readlink(filepath.Join(dir, "driver"))
		if err != nil {
			continue
		}
		g := &gpu{dir: dir, Driver: filepath.Base(link)}
		vendor := strings.TrimPrefix(readText(filepath.Join(dir, "vendor")), "0x")
		device := strings.TrimPrefix(readText(filepath.Join(dir, "device")), "0x")
		g.Name = pciName("/usr/share/hwdata/pci.ids", vendor, device)
		if g.Name == "" {
			g.Name = vendor + ":" + device
		}
		if g.Driver == "nouveau" {
			nodes, _ := filepath.Glob(filepath.Join(dir, "drm/renderD*"))
			if len(nodes) > 0 {
				g.node = filepath.Join(dev, "dri", filepath.Base(nodes[0]))
			}
			g.feed.path = GPUFeedPath
		}
		return g
	}
	return nil
}

// pciName looks a card up in the list of hardware names.
func pciName(list, vendor, device string) string {
	f, err := os.Open(list)
	if err != nil {
		return ""
	}
	defer f.Close()
	in := false
	for sc := bufio.NewScanner(f); sc.Scan(); {
		line := sc.Text()
		switch {
		case line == "" || line[0] == '#':
		case line[0] != '\t':
			in = strings.HasPrefix(line, vendor+" ")
		case in && strings.HasPrefix(line, "\t"+device+" "):
			name := strings.TrimSpace(line[5:])
			// "GA102 [GeForce RTX 3090]": the name on the box is in the brackets.
			if i, j := strings.Index(name, "["), strings.LastIndex(name, "]"); i >= 0 && j > i {
				name = name[i+1 : j]
			}
			return name
		}
	}
	return ""
}

const (
	nouveauGetparam = 3<<30 | 16<<16 | 'd'<<8 | 0x40 // _IOWR('d', 0x40, two u64)
	paramVRAMSize   = 8
	paramVRAMUsed   = 19
)

func param(node *os.File, id uint64) (float64, bool) {
	arg := [2]uint64{id, 0}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, node.Fd(), nouveauGetparam, uintptr(unsafe.Pointer(&arg)))
	return float64(arg[1]), errno == 0
}

// read adds the numbers of the card that its driver gives out. nouveau tells
// everyone the memory in use, but the load only to root: see GPUFeed.
func (g *gpu) read(s map[string]float64) {
	// Asking a sleeping card for numbers would wake it up.
	if g == nil || readText(filepath.Join(g.dir, "power/runtime_status")) == "suspended" {
		return
	}
	put := func(key string, v float64, ok bool) {
		if ok {
			s[key] = v
		}
	}
	sysNum := func(key, file string) {
		v, ok := readNum(filepath.Join(g.dir, file))
		put(key, v, ok)
	}
	sysNum("gpu", "gpu_busy_percent")
	sysNum("gpu.mem", "mem_info_vram_used")
	sysNum("gpu.size", "mem_info_vram_total")
	if g.node == "" {
		return
	}
	put("gpu", g.feed.load, g.feed.use != nil)
	if node, err := os.OpenFile(g.node, os.O_RDWR, 0); err == nil {
		defer node.Close()
		v, ok := param(node, paramVRAMUsed)
		put("gpu.mem", v, ok)
		v, ok = param(node, paramVRAMSize)
		put("gpu.size", v, ok)
	}
}

// drmUse reads the busy time (ns) and the memory of one open GPU file, in the
// fdinfo format that amdgpu, i915 and xe share. id tells copies of one apart.
func drmUse(fdinfo string) (id string, busy, vram float64) {
	for line := range strings.Lines(fdinfo) {
		key, rest, ok := strings.Cut(line, ":")
		f := strings.Fields(rest)
		if !ok || len(f) == 0 {
			continue
		}
		switch {
		case key == "drm-client-id":
			id = f[0]
		case strings.HasPrefix(key, "drm-engine-") && !strings.HasPrefix(key, "drm-engine-capacity"):
			busy += num(f[0])
		case key == "drm-resident-vram" || key == "drm-resident-vram0" || key == "drm-memory-vram":
			v := num(f[0])
			if len(f) > 1 {
				v *= map[string]float64{"KiB": 1 << 10, "MiB": 1 << 20}[f[1]]
			}
			vram = max(vram, v)
		}
	}
	return id, busy, vram
}
