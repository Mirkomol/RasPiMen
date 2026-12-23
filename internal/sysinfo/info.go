package sysinfo

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/run"
)

// Disk is one mounted block device.
type Disk struct {
	Device string `json:"device"`
	Mount  string `json:"mount"`
	FSType string `json:"fsType"`
	Total  uint64 `json:"total"`
	Used   uint64 `json:"used"`
	Free   uint64 `json:"free"`
}

// Throttle holds the firmware's power and heat flags.
type Throttle struct {
	UnderVoltage     bool `json:"underVoltage"`
	Throttled        bool `json:"throttled"`
	UnderVoltagePast bool `json:"underVoltagePast"`
	ThrottledPast    bool `json:"throttledPast"`
}

// Info describes the machine.
type Info struct {
	Model          string    `json:"model"`
	Hostname       string    `json:"hostname"`
	OS             string    `json:"os"`
	Kernel         string    `json:"kernel"`
	Arch           string    `json:"arch"`
	Cores          int       `json:"cores"`
	UptimeSeconds  int64     `json:"uptimeSeconds"`
	Disks          []Disk    `json:"disks"`
	Throttle       *Throttle `json:"throttle"`
	RebootRequired bool      `json:"rebootRequired"`
}

func (c *Collector) Info(ctx context.Context) Info {
	host, _ := os.Hostname()
	info := Info{
		Model:    c.read("proc/device-tree/model"),
		Hostname: host,
		OS:       osName(c.read("etc/os-release")),
		Kernel:   c.read("proc/sys/kernel/osrelease"),
		Arch:     runtime.GOARCH,
		Cores:    runtime.NumCPU(),
		Disks:    disks(c.read("proc/mounts")),
	}
	if f := strings.Fields(c.read("proc/uptime")); len(f) > 0 {
		up, _ := strconv.ParseFloat(f[0], 64)
		info.UptimeSeconds = int64(up)
	}
	if out, err := run.Output(ctx, 2*time.Second, "vcgencmd", "get_throttled"); err == nil {
		info.Throttle = parseThrottled(out)
	}
	_, err := os.Stat(c.path("run/reboot-required"))
	info.RebootRequired = err == nil
	return info
}

func osName(release string) string {
	for line := range strings.Lines(release) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return runtime.GOOS
}

func parseThrottled(out string) *Throttle {
	_, hex, ok := strings.Cut(strings.TrimSpace(out), "throttled=0x")
	if !ok {
		return nil
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return nil
	}
	bit := func(n uint) bool { return v&(1<<n) != 0 }
	return &Throttle{
		UnderVoltage: bit(0), Throttled: bit(1) || bit(2) || bit(3),
		UnderVoltagePast: bit(16), ThrottledPast: bit(17) || bit(18) || bit(19),
	}
}

func disks(mounts string) []Disk {
	out := []Disk{}
	seen := map[string]bool{}
	for line := range strings.Lines(mounts) {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[0], "/dev/") || strings.HasPrefix(f[0], "/dev/loop") || seen[f[0]] {
			continue
		}
		mount := strings.ReplaceAll(f[1], `\040`, " ")
		var st syscall.Statfs_t
		if syscall.Statfs(mount, &st) != nil {
			continue
		}
		seen[f[0]] = true
		size := uint64(st.Bsize)
		out = append(out, Disk{
			Device: f[0], Mount: mount, FSType: f[2],
			Total: st.Blocks * size, Used: (st.Blocks - st.Bfree) * size, Free: uint64(st.Bavail) * size,
		})
	}
	return out
}
