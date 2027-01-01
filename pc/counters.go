package pc

// counters turns the kernel's running totals into rates.
func (s *Sampler) counters(n map[string]float64, dt float64) {
	vm := fields(s.text("vmstat"))
	now := map[string]float64{
		"cpu.switches": s.cpu.count["ctxt"], "cpu.interrupts": s.cpu.count["intr"],
		"procs.started": s.cpu.count["processes"],
		"swap.in":       vm["pswpin"] * pageSize, "swap.out": vm["pswpout"] * pageSize,
		"mem.faults": vm["pgmajfault"], "mem.killed": vm["oom_kill"],
	}
	head, vals := "", ""
	for _, line := range splitLines(s.text("net/snmp")) {
		if len(line) > 4 && line[:4] == "Tcp:" {
			head, vals = vals, line
		}
	}
	tcp := zip(head, vals)
	now["net.resent"] = tcp["RetransSegs"]
	n["net.open"] = tcp["CurrEstab"]
	for k, v := range now {
		if was, ok := s.countWas[k]; ok {
			n[k] = max(0, v-was) / dt
		}
	}
	s.countWas = now
	if f := splitFields(s.text("loadavg")); len(f) > 2 {
		n["cpu.queue"] = num(f[0])
	}
}

func (s *Sampler) devices(n map[string]float64, dt float64) {
	nets, disks := parseNet(s.text("net/dev")), parseDisks(s.text("diskstats"))
	for name, is := range nets {
		was, ok := s.netWas[name]
		tunnel := !s.nics[name] && isTunnel(name)
		if !ok || (!s.nics[name] && !tunnel) {
			continue
		}
		rx, tx := max(0, is["rx"]-was["rx"])/dt, max(0, is["tx"]-was["tx"])/dt
		n["net:"+name+":rx"], n["net:"+name+":tx"] = rx, tx
		if !tunnel { // its bytes pass the real card as well
			n["net.rx"] += rx
			n["net.tx"] += tx
			n["net.lost"] += max(0, is["lost"]-was["lost"]) / dt
		}
	}
	for name, is := range disks {
		was, ok := s.diskWas[name]
		if !ok || !s.disks[name] {
			continue
		}
		rate := func(k string) float64 { return max(0, is[k]-was[k]) / dt }
		n["disk.read"] += rate("read")
		n["disk.write"] += rate("write")
		n["disk.ops"] += rate("ops")
		n["disk:"+name+":busy"] = min(100, rate("busy")/10)
		n["disk.busy"] = max(n["disk.busy"], n["disk:"+name+":busy"])
		if ops := is["ops"] - was["ops"]; ops > 0 {
			n["disk.wait"] = max(n["disk.wait"], (is["wait"]-was["wait"])/ops)
		}
	}
	s.netWas, s.diskWas = nets, disks
}

// stalls is the share of time in which work stood still for want of a part.
func (s *Sampler) stalls(n map[string]float64, dt float64) {
	now := map[string]float64{}
	now["stall.cpu"], _ = pressure(s.text("pressure/cpu"))
	now["stall.mem"], _ = pressure(s.text("pressure/memory"))
	now["stall.disk"], _ = pressure(s.text("pressure/io"))
	for k, v := range now {
		if was, ok := s.psiWas[k]; ok {
			n[k] = min(100, max(0, v-was)/dt/1e4)
		}
	}
	s.psiWas = now
}
