// Package sysinfo reads hardware and process data directly from /proc and /sys.
package sysinfo

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	SampleInterval = 2 * time.Second
	liveCapacity   = 300  // 10 minutes at 2 s
	dayCapacity    = 1440 // 24 hours at 1 min
	samplesPerMin  = int(time.Minute / SampleInterval)
)

// Sample is one point of the live metrics. Rates are bytes per second.
type Sample struct {
	Time      int64     `json:"t"`
	CPU       float64   `json:"cpu"`
	Cores     []float64 `json:"cores,omitempty"`
	MemUsed   uint64    `json:"memUsed"`
	MemTotal  uint64    `json:"memTotal"`
	SwapUsed  uint64    `json:"swapUsed"`
	SwapTotal uint64    `json:"swapTotal"`
	Temp      *float64  `json:"temp"`
	FanRPM    *int      `json:"fanRpm"`
	Load1     float64   `json:"load1"`
	NetRx     float64   `json:"netRx"`
	NetTx     float64   `json:"netTx"`
	DiskRead  float64   `json:"diskRead"`
	DiskWrite float64   `json:"diskWrite"`
}

type cpuTimes struct{ busy, total uint64 }

type counters struct {
	at             time.Time
	cpu            []cpuTimes // index 0 is the total
	rx, tx, rd, wr uint64
}

// Collector samples the machine and keeps a short history in memory. Nothing is
// written to disk, which spares the SD card.
type Collector struct {
	root string

	mu   sync.RWMutex
	live []Sample
	day  []Sample
	subs map[chan Sample]struct{}

	prev   counters
	minute []Sample
}

// NewCollector reads from root, which is "/" except in tests.
func NewCollector(root string) *Collector {
	return &Collector{root: root, subs: map[chan Sample]struct{}{}}
}

// Run samples until ctx ends.
func (c *Collector) Run(ctx context.Context) {
	c.prev = c.readCounters()
	tick := time.NewTicker(SampleInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.record(c.sample())
		}
	}
}

func (c *Collector) sample() Sample {
	cur := c.readCounters()
	s := Sample{Time: cur.at.UnixMilli()}
	for i := range cur.cpu {
		if i >= len(c.prev.cpu) {
			break
		}
		p := percent(c.prev.cpu[i], cur.cpu[i])
		if i == 0 {
			s.CPU = p
		} else {
			s.Cores = append(s.Cores, p)
		}
	}
	secs := cur.at.Sub(c.prev.at).Seconds()
	s.NetRx = rate(c.prev.rx, cur.rx, secs)
	s.NetTx = rate(c.prev.tx, cur.tx, secs)
	s.DiskRead = rate(c.prev.rd, cur.rd, secs)
	s.DiskWrite = rate(c.prev.wr, cur.wr, secs)
	c.prev = cur

	mem := c.meminfo()
	s.MemTotal = mem["MemTotal"]
	s.MemUsed = sub(mem["MemTotal"], mem["MemAvailable"])
	s.SwapTotal = mem["SwapTotal"]
	s.SwapUsed = sub(mem["SwapTotal"], mem["SwapFree"])
	s.Temp = c.temperature()
	s.FanRPM = c.fan()
	if f := strings.Fields(c.read("proc/loadavg")); len(f) > 0 {
		s.Load1, _ = strconv.ParseFloat(f[0], 64)
	}
	return s
}

func (c *Collector) record(s Sample) {
	c.minute = append(c.minute, s)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.live = push(c.live, s, liveCapacity)
	if len(c.minute) >= samplesPerMin {
		c.day = push(c.day, average(c.minute), dayCapacity)
		c.minute = nil
	}
	for ch := range c.subs {
		select {
		case ch <- s:
		default: // a slow client skips samples instead of blocking the collector
		}
	}
}

func push(list []Sample, s Sample, limit int) []Sample {
	if len(list) >= limit {
		copy(list, list[1:])
		list = list[:limit-1]
	}
	return append(list, s)
}

func average(list []Sample) Sample {
	out := list[len(list)-1]
	out.Cores = nil
	n := float64(len(list))
	var cpu, rx, tx, rd, wr, mem, temp float64
	temps := 0
	for _, s := range list {
		cpu += s.CPU
		rx += s.NetRx
		tx += s.NetTx
		rd += s.DiskRead
		wr += s.DiskWrite
		mem += float64(s.MemUsed)
		if s.Temp != nil {
			temp += *s.Temp
			temps++
		}
	}
	out.CPU, out.NetRx, out.NetTx = cpu/n, rx/n, tx/n
	out.DiskRead, out.DiskWrite, out.MemUsed = rd/n, wr/n, uint64(mem/n)
	if temps > 0 {
		t := temp / float64(temps)
		out.Temp = &t
	}
	return out
}

// History returns the stored points: "day" is per-minute, anything else is live.
func (c *Collector) History(span string) []Sample {
	c.mu.RLock()
	defer c.mu.RUnlock()
	src := c.live
	if span == "day" {
		src = c.day
	}
	return append([]Sample{}, src...)
}

// Subscribe delivers new samples until the returned function is called.
func (c *Collector) Subscribe() (<-chan Sample, func()) {
	ch := make(chan Sample, 4)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
}

func (c *Collector) path(p string) string { return filepath.Join(c.root, p) }

func (c *Collector) read(p string) string {
	raw, err := os.ReadFile(c.path(p))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
}

func (c *Collector) readCounters() counters {
	out := counters{at: time.Now()}
	out.cpu = parseCPU(c.read("proc/stat"))
	out.rx, out.tx = c.netBytes()
	out.rd, out.wr = parseDiskstats(c.read("proc/diskstats"))
	return out
}

func parseCPU(stat string) []cpuTimes {
	var out []cpuTimes
	for line := range strings.Lines(stat) {
		if !strings.HasPrefix(line, "cpu") {
			break
		}
		f := strings.Fields(line)
		var t cpuTimes
		// user nice system idle iowait irq softirq steal; guest is part of user
		for i := 1; i < len(f) && i <= 8; i++ {
			v, _ := strconv.ParseUint(f[i], 10, 64)
			t.total += v
			if i != 4 && i != 5 {
				t.busy += v
			}
		}
		out = append(out, t)
	}
	return out
}

func percent(a, b cpuTimes) float64 {
	if b.total <= a.total || b.busy < a.busy {
		return 0
	}
	return float64(b.busy-a.busy) / float64(b.total-a.total) * 100
}

func rate(a, b uint64, secs float64) float64 {
	if secs <= 0 || b < a {
		return 0
	}
	return float64(b-a) / secs
}

func sub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

// netBytes counts physical interfaces only: bridges, veth pairs and tunnels
// would count the same traffic twice.
func (c *Collector) netBytes() (rx, tx uint64) {
	devs, _ := filepath.Glob(c.path("sys/class/net/*/device"))
	for _, d := range devs {
		dir := filepath.Dir(d)
		rx += readUint(filepath.Join(dir, "statistics/rx_bytes"))
		tx += readUint(filepath.Join(dir, "statistics/tx_bytes"))
	}
	return rx, tx
}

func readUint(path string) uint64 {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	return v
}

var wholeDisk = regexp.MustCompile(`^(mmcblk\d+|sd[a-z]+|nvme\d+n\d+)$`)

func parseDiskstats(s string) (read, written uint64) {
	for line := range strings.Lines(s) {
		f := strings.Fields(line)
		if len(f) < 10 || !wholeDisk.MatchString(f[2]) {
			continue
		}
		r, _ := strconv.ParseUint(f[5], 10, 64)
		w, _ := strconv.ParseUint(f[9], 10, 64)
		read += r * 512
		written += w * 512
	}
	return read, written
}

func (c *Collector) meminfo() map[string]uint64 {
	out := map[string]uint64{}
	sc := bufio.NewScanner(strings.NewReader(c.read("proc/meminfo")))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if f := strings.Fields(v); ok && len(f) > 0 {
			n, _ := strconv.ParseUint(f[0], 10, 64)
			out[k] = n * 1024
		}
	}
	return out
}

func (c *Collector) temperature() *float64 {
	v, err := strconv.ParseFloat(c.read("sys/class/thermal/thermal_zone0/temp"), 64)
	if err != nil {
		return nil
	}
	v /= 1000
	return &v
}

func (c *Collector) fan() *int {
	files, _ := filepath.Glob(c.path("sys/class/hwmon/hwmon*/fan1_input"))
	if len(files) == 0 {
		return nil
	}
	v := int(readUint(files[0]))
	return &v
}
