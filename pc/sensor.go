package pc

import (
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// sensorName turns a chip and its label into a name for a person, or "" for a
// sensor that is a copy of another or a pin with nothing on it. Names may
// repeat (two RAM sticks): numbered gives each its own.
func sensorName(chip, label string) string {
	label = strings.ReplaceAll(label, "_", " ")
	switch {
	case chip == "k10temp" || chip == "zenpower":
		if d, ok := strings.CutPrefix(label, "Tccd"); ok {
			return "CPU die " + d
		}
		if label == "Tdie" {
			return ""
		}
		return "CPU"
	case chip == "coretemp":
		if strings.HasPrefix(label, "Package") {
			return "CPU"
		}
		return "CPU " + strings.ToLower(label)
	case chip == "gpufan" || chip == "amdgpu" || chip == "nouveau" || chip == "radeon" || chip == "i915" || chip == "xe":
		switch strings.ToLower(label) {
		case "hot spot", "junction":
			return "GPU hot spot"
		case "memory", "mem", "vram":
			return "GPU memory"
		}
		return "GPU"
	case chip == "nvme" || chip == "drivetemp":
		if label != "" && label != "Composite" {
			return ""
		}
		return "SSD"
	case chip == "spd5118" || chip == "jc42":
		return "RAM"
	case strings.HasPrefix(chip, "nct") || strings.HasPrefix(chip, "it8") || strings.HasPrefix(chip, "f718"):
		switch label {
		case "SYSTIN":
			return "Board"
		case "CPUTIN":
			return "CPU socket"
		}
		return ""
	case strings.HasPrefix(chip, "r8169") || strings.HasPrefix(chip, "iwlwifi") || strings.HasPrefix(chip, "mt7"):
		return "Network card"
	case strings.HasSuffix(chip, "xhci"):
		return "USB chip"
	case label != "":
		return chip + " " + label
	}
	return chip
}

// numbered gives the second and later sensor of one name a number.
func numbered(seen map[string]int, name string) string {
	seen[name]++
	if n := seen[name]; n > 1 {
		return name + " " + strconv.Itoa(n)
	}
	return name
}

// sensor is one input file below /sys/class/hwmon.
type sensor struct {
	key, path string
	scale     float64
}

var digits = regexp.MustCompile(`[0-9]+`)

func less(a, b string) bool {
	x, _ := strconv.Atoi(digits.FindString(filepath.Base(a)))
	y, _ := strconv.Atoi(digits.FindString(filepath.Base(b)))
	return x < y
}

// findSensors lists the temperature, fan and power inputs of this PC.
func findSensors(sys string) []sensor {
	var out []sensor
	seen := map[string]int{}
	chips, _ := filepath.Glob(filepath.Join(sys, "class/hwmon/hwmon*"))
	sort.Slice(chips, func(i, j int) bool { return less(chips[i], chips[j]) })
	for _, dir := range chips {
		chip := readText(filepath.Join(dir, "name"))
		label := func(file string) string {
			return readText(strings.TrimSuffix(filepath.Join(dir, file), "_input") + "_label")
		}
		glob := func(pattern string) []string {
			files, _ := filepath.Glob(filepath.Join(dir, pattern))
			sort.Slice(files, func(i, j int) bool { return less(files[i], files[j]) })
			return files
		}
		for _, f := range glob("temp*_input") {
			if name := sensorName(chip, label(filepath.Base(f))); name != "" {
				out = append(out, sensor{numbered(seen, "temp:"+name), f, 1e-3})
			}
		}
		gpu := strings.HasPrefix(sensorName(chip, ""), "GPU")
		for _, f := range glob("fan*_input") {
			name := "Fan " + digits.FindString(filepath.Base(f))
			if gpu {
				name = "GPU fan"
			} else if v, _ := readNum(f); v == 0 {
				continue // no fan on this plug
			}
			out = append(out, sensor{numbered(seen, "fan:"+name), f, 1})
		}
		if gpu {
			for _, f := range append(glob("power1_average"), glob("power1_input")...) {
				out = append(out, sensor{"gpu.watt", f, 1e-6})
				break
			}
		}
	}
	return out
}
