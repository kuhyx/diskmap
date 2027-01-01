package pc

import "strings"

// fromChart turns one line of a netdata chart into the numbers of a row.
func fromChart(chart, sensor string, v map[string]float64, s map[string]float64) {
	switch {
	case chart == "system.cpu":
		s["cpu.user"], s["cpu.system"], s["cpu.iowait"] = v["user"]+v["nice"], v["system"], v["iowait"]
		s["cpu.irq"] = v["irq"] + v["softirq"] + v["steal"]
		s["cpu"] = s["cpu.user"] + s["cpu.system"] + s["cpu.irq"]
	case chart == "system.ram":
		s["mem.used"], s["mem.free"], s["mem.cache"] = v["used"]*(1<<20), v["free"]*(1<<20), (v["cached"]+v["buffers"])*(1<<20)
		s["mem.size"] = s["mem.used"] + s["mem.free"] + s["mem.cache"]
	case chart == "mem.swap":
		s["swap.used"] = v["used"] * (1 << 20)
	case chart == wattsChart:
		s["cpu.watt"] = v["power"]
	case chart == "disk_space./":
		s["space.used"] = v["used"] * (1 << 30)
	case strings.HasPrefix(chart, "net."):
		s["net.rx"], s["net.tx"] = s["net.rx"]+abs(v["received"])*125, s["net.tx"]+abs(v["sent"])*125
	case strings.HasPrefix(chart, "disk."):
		s["disk.read"], s["disk.write"] = s["disk.read"]+abs(v["reads"])*1024, s["disk.write"]+abs(v["writes"])*1024
	case strings.HasPrefix(chart, "disk_util."):
		s["disk.busy"] = max(s["disk.busy"], v["utilization"])
	case sensor != "":
		if x := v["input"]; x > 0 || strings.HasPrefix(sensor, "fan:") {
			s[sensor] = x
		}
	}
}

func abs(v float64) float64 { return max(v, -v) }

// chartSensor names the sensor of a chart like
// sensors.temperature_k10temp-pci-00c3_temp1_Tctl_input.
func chartSensor(chart string) string {
	kind, rest, ok := strings.Cut(strings.TrimPrefix(chart, "sensors."), "_")
	if !ok || !strings.HasPrefix(chart, "sensors.") || !strings.HasSuffix(rest, "_input") {
		return ""
	}
	chip, _, _ := strings.Cut(rest, "-")
	tail := strings.TrimSuffix(rest[strings.LastIndex(rest, "-")+1:], "_input") // 00c3_temp1_Tctl
	parts := strings.SplitN(tail, "_", 3)
	if len(parts) < 2 {
		return ""
	}
	label := ""
	if len(parts) == 3 {
		label = parts[2]
	}
	name := sensorName(chip, label)
	switch {
	case kind == "temperature" && name != "":
		return "temp:" + name
	case kind == "fan" && strings.HasPrefix(name, "GPU"):
		return "fan:GPU fan"
	case kind == "fan":
		return "fan:Fan " + digits.FindString(parts[1])
	}
	return ""
}
