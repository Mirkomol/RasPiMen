package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSampleFromFixture(t *testing.T) {
	root := t.TempDir()
	write(t, root, "proc/stat", "cpu 100 0 100 800 0 0 0 0 0 0\ncpu0 100 0 100 800 0 0 0 0 0 0\nintr 1\n")
	write(t, root, "proc/meminfo", "MemTotal: 1000 kB\nMemAvailable: 400 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n")
	write(t, root, "sys/class/thermal/thermal_zone0/temp", "47400\n")
	c := NewCollector(root)
	c.prev = c.readCounters()
	write(t, root, "proc/stat", "cpu 150 0 150 900 0 0 0 0 0 0\ncpu0 150 0 150 900 0 0 0 0 0 0\nintr 1\n")
	s := c.sample()
	if s.CPU != 50 || len(s.Cores) != 1 {
		t.Errorf("cpu = %v cores = %v", s.CPU, s.Cores)
	}
	if s.MemUsed != 600*1024 {
		t.Errorf("memUsed = %d", s.MemUsed)
	}
	if s.Temp == nil || *s.Temp != 47.4 {
		t.Errorf("temp = %v", s.Temp)
	}
	if s.FanRPM != nil {
		t.Error("fan reported without a fan")
	}
}

func TestDiskstatsSkipsPartitions(t *testing.T) {
	r, w := parseDiskstats("179 0 mmcblk0 1 0 10 0 1 0 20 0 0 0 0\n179 1 mmcblk0p1 1 0 10 0 1 0 20 0 0 0 0\n")
	if r != 5120 || w != 10240 {
		t.Errorf("got %d %d", r, w)
	}
}

func TestParseStatWithAwkwardName(t *testing.T) {
	p, ticks, ok := parseStat("42 (a) (b c) S 1 42 42 0 -1 0 0 0 0 0 7 3 0 0 20 0 5 0 999 1000 25 0")
	if !ok || p.PID != 42 || p.Name != "a) (b c" || ticks != 10 || p.Threads != 5 || p.Start != 999 {
		t.Errorf("got %+v ticks=%d ok=%v", p, ticks, ok)
	}
}

func TestParseThrottled(t *testing.T) {
	got := parseThrottled("throttled=0x50001\n")
	if got == nil || !got.UnderVoltage || got.Throttled || !got.UnderVoltagePast || !got.ThrottledPast {
		t.Errorf("got %+v", got)
	}
}

func TestHistoryIsBounded(t *testing.T) {
	c := NewCollector(t.TempDir())
	for i := range liveCapacity + 5 {
		c.record(Sample{Time: int64(i)})
	}
	h := c.History("live")
	if len(h) != liveCapacity || h[len(h)-1].Time != liveCapacity+4 {
		t.Errorf("len=%d last=%d", len(h), h[len(h)-1].Time)
	}
	if len(c.History("day")) != (liveCapacity+5)/samplesPerMin {
		t.Errorf("day points = %d", len(c.History("day")))
	}
}
