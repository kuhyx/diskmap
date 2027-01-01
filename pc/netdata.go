package pc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// netdata is a monitor that many PCs run already. It has root, so it knows the
// CPU's watts, and its past fills the history from before the recorder.
const netdataURL = "http://127.0.0.1:19999/api/v1/"

const wattsChart = "cpu.powercap_intel_rapl_zone_package-0"

type netdataTable struct {
	Labels []string     `json:"labels"`
	Data   [][]*float64 `json:"data"`
}

func netdataGet(c *http.Client, path string, q url.Values, out any) error {
	res, err := c.Get(netdataURL + path + "?" + q.Encode())
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("netdata %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

var (
	quick     = &http.Client{Timeout: 300 * time.Millisecond}
	wattsLock sync.Mutex
	wattsRest time.Time // no netdata here: do not ask before this
)

func netdataWatts() (float64, bool) {
	wattsLock.Lock()
	defer wattsLock.Unlock()
	if time.Now().Before(wattsRest) {
		return 0, false
	}
	var t netdataTable
	q := url.Values{"chart": {wattsChart}, "after": {"-5"}, "points": {"1"}, "format": {"json"}}
	if err := netdataGet(quick, "data", q, &t); err != nil || len(t.Data) == 0 || len(t.Data[0]) < 2 || t.Data[0][1] == nil {
		wattsRest = time.Now().Add(5 * time.Minute)
		return 0, false
	}
	return *t.Data[0][1], true
}

// ImportNetdata fills the time before the recorder with what netdata kept:
// the numbers of the whole PC, and its programs from before appsUntil.
func (s *Store) ImportNetdata(appsUntil int64, log func(string)) error {
	c := &http.Client{Timeout: time.Minute}
	var list struct {
		Charts map[string]struct {
			First int64 `json:"first_entry"`
		} `json:"charts"`
	}
	if err := netdataGet(c, "charts", nil, &list); err != nil {
		return err
	}
	nics, disks := realDevices("/sys", "class/net"), realDevices("/sys", "block")
	names, seen, sensors := []string{}, map[string]int{}, map[string]string{}
	oldest := time.Now().Unix()
	for name, x := range list.Charts {
		dev := name[strings.Index(name, ".")+1:]
		app := strings.HasPrefix(name, "app.") && (strings.HasSuffix(name, "_cpu_utilization") || strings.HasSuffix(name, "_mem_private_usage") || strings.HasSuffix(name, "_disk_physical_io"))
		switch {
		case name == "system.cpu" || name == "system.ram" || name == "mem.swap" || name == wattsChart || name == "disk_space./",
			strings.HasPrefix(name, "net.") && nics[dev], strings.HasPrefix(name, "disk") && disks[dev] && (strings.HasPrefix(name, "disk.") || strings.HasPrefix(name, "disk_util.")),
			chartSensor(name) != "", app:
			names, oldest = append(names, name), min(oldest, x.First)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if key := chartSensor(name); key != "" {
			sensors[name] = numbered(seen, key)
		}
	}
	for _, t := range tiers[2:] {
		end, _ := s.span(t, true)
		if end == 0 {
			end = time.Now().Unix()
		}
		end -= end % t.step
		from := oldest - oldest%day
		if t.keep > 0 {
			from = max(from, end-end%day-60*day)
		}
		span := 1440 * t.step // as many steps as one question may ask for
		for ; from < end; from += span {
			if err := s.netdataSpan(c, t, from, min(end, from+span), appsUntil, names, sensors); err != nil {
				return err
			}
			log("netdata " + t.name + " " + dayName(from))
		}
	}
	return nil
}

func (s *Store) netdataSpan(c *http.Client, t tier, from, to, appsUntil int64, names []string, sensors map[string]string) error {
	mean, apps := map[int64]map[string]float64{}, map[int64]map[string]App{}
	tabs, slots, wait := make([]netdataTable, len(names)), make(chan struct{}, 6), sync.WaitGroup{}
	for i, name := range names {
		if strings.HasPrefix(name, "app.") && from >= appsUntil {
			continue
		}
		slots <- struct{}{}
		wait.Go(func() {
			defer func() { <-slots }()
			q := url.Values{"chart": {name}, "after": {fmt.Sprint(from)}, "before": {fmt.Sprint(to)}, "points": {fmt.Sprint((to - from) / t.step)}, "format": {"json"}}
			if netdataGet(c, "data", q, &tabs[i]) != nil {
				tabs[i] = netdataTable{} // a chart without data in this stretch
			}
		})
	}
	wait.Wait()
	for i, name := range names {
		app, tab := strings.HasPrefix(name, "app."), tabs[i]
		for _, line := range tab.Data {
			v := map[string]float64{}
			for i := 1; i < len(line) && i < len(tab.Labels); i++ {
				if line[i] != nil {
					v[tab.Labels[i]] = *line[i]
				}
			}
			if len(v) == 0 || line[0] == nil {
				continue
			}
			at := int64(*line[0]) - t.step
			at -= at % t.step
			if mean[at] == nil {
				mean[at], apps[at] = map[string]float64{}, map[string]App{}
			}
			if !app {
				fromChart(name, sensors[name], v, mean[at])
			} else if at < appsUntil {
				key, kind := name[4:], ""
				for _, k := range []string{"_cpu_utilization", "_mem_private_usage", "_disk_physical_io"} {
					if p, ok := strings.CutSuffix(key, k); ok {
						key, kind = p, k
					}
				}
				a := apps[at][key]
				switch kind {
				case "_cpu_utilization":
					a[CPU] = (v["user"] + v["system"]) / 100
					a[CPUPeak] = a[CPU]
				case "_mem_private_usage":
					a[Mem] = v["mem"] * (1 << 20)
					a[MemPeak] = a[Mem]
				default:
					a[Read], a[Write] = abs(v["reads"])*1024, abs(v["writes"])*1024
				}
				apps[at][key] = a
			}
		}
	}
	days := map[string][]Row{}
	for at, v := range mean {
		r := Row{T: at, D: float64(t.step), S: map[string]Stat{}, A: apps[at]}
		for k, x := range v {
			r.S[k] = Stat{x, x}
		}
		days[dayName(at)] = append(days[dayName(at)], r)
	}
	for name, rows := range days {
		sort.Slice(rows, func(i, j int) bool { return rows[i].T < rows[j].T })
		if err := s.writeDay(t, name, "netdata", rows); err != nil {
			return err
		}
	}
	return nil
}
