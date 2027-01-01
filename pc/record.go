package pc

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

// RecordEvery is the time between two looks of the recorder. A look takes
// about 50 ms on one core, so this costs 1% of it.
const RecordEvery = 5 * time.Second

// Record writes the history until ctx ends. The store must be claimed.
func Record(ctx context.Context, store *Store) error {
	s, tick := NewSampler(), time.NewTicker(RecordEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return store.Flush()
		case <-tick.C:
			if err := store.Add(s.Next().Row); err != nil {
				return err
			}
		}
	}
}

// Facts are what stays the same: the names of the parts.
type Facts struct {
	Host  string `json:"host"`
	CPU   string `json:"cpu"`
	Cores int    `json:"cores"`
	GPU   string `json:"gpu"`
	// Driver is the one of the GPU; not every driver tells the load.
	Driver string `json:"driver"`
	Boot   int64  `json:"boot"`
}

// Facts names the parts of this PC.
func (s *Sampler) Facts() Facts {
	f := Facts{Cores: len(s.cpu.cores), Boot: s.boot}
	f.Host, _ = os.Hostname()
	for _, line := range splitLines(s.text("cpuinfo")) {
		if name, ok := strings.CutPrefix(line, "model name"); ok {
			f.CPU = strings.TrimLeft(name, "\t :")
			break
		}
	}
	if s.gpu != nil {
		f.GPU, f.Driver = s.gpu.Name, s.gpu.Driver
	}
	return f
}

// Import fills the time before the recorder's first row from the monitors that
// ran before it: netdata, and atop's logs.
func (s *Store) Import(log func(string)) error {
	until, _ := s.span(tiers[len(tiers)-1], true)
	// The first hour began before the recorder did; the minutes know better.
	if first, _ := s.span(tiers[1], true); first > until && first < until+3600 {
		until = first
	}
	if until == 0 {
		until = time.Now().Unix()
	}
	logs := AtopFiles()
	apps := until
	if len(logs) > 0 {
		if t, err := time.ParseInLocation("atop_20060102", logs[0][strings.LastIndex(logs[0], "/")+1:], time.Local); err == nil {
			apps = min(apps, t.Unix())
		}
	}
	if err := s.ImportNetdata(apps, log); err != nil {
		log("netdata: " + err.Error())
	}
	share := OwnShare("/proc")
	// Each log has its own files, so several can be read at once. Each keeps an
	// atop and a parser busy.
	var wg sync.WaitGroup
	free := make(chan struct{}, max(1, runtime.NumCPU()/3))
	for _, path := range logs {
		if s.hasAtop(path) {
			continue
		}
		wg.Add(1)
		free <- struct{}{}
		go func() {
			defer func() { <-free; wg.Done() }()
			if err := s.ImportAtop(path, until, share); err != nil {
				log(err.Error())
				return
			}
			log(path)
		}()
	}
	wg.Wait()
	return nil
}
