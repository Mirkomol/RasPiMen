package sysinfo

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const clockTicks = 100 // USER_HZ on every Linux architecture the Pi uses

// Process is one row of the task list. CPU is a share of one core.
type Process struct {
	PID     int     `json:"pid"`
	Name    string  `json:"name"`
	Command string  `json:"command"`
	User    string  `json:"user"`
	State   string  `json:"state"`
	CPU     float64 `json:"cpu"`
	Memory  uint64  `json:"memory"`
	Threads int     `json:"threads"`
	Start   uint64  `json:"start"` // clock ticks since boot; identifies a PID across reuse
}

type procUsage struct{ start, ticks uint64 }

// Processes lists tasks, computing CPU use since the previous call.
type Processes struct {
	root   string
	mu     sync.Mutex
	prev   map[int]procUsage
	prevAt time.Time
	users  map[string]string
}

func NewProcesses(root string) *Processes {
	return &Processes{root: root, users: map[string]string{}}
}

func (p *Processes) List() []Process {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.prevAt) > 30*time.Second {
		p.scan()
		time.Sleep(400 * time.Millisecond)
	}
	return p.scan()
}

func (p *Processes) scan() []Process {
	now := time.Now()
	secs := now.Sub(p.prevAt).Seconds()
	cur := map[int]procUsage{}
	out := []Process{}
	dirs, _ := filepath.Glob(filepath.Join(p.root, "proc/[0-9]*"))
	for _, dir := range dirs {
		raw, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			continue
		}
		proc, ticks, ok := parseStat(string(raw))
		if !ok {
			continue
		}
		cur[proc.PID] = procUsage{proc.Start, ticks}
		if old, ok := p.prev[proc.PID]; ok && old.start == proc.Start && ticks >= old.ticks && secs > 0 {
			proc.CPU = float64(ticks-old.ticks) / clockTicks / secs * 100
		}
		cmd, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
		proc.Command = strings.TrimSpace(strings.ReplaceAll(string(cmd), "\x00", " "))
		if st, err := os.Stat(dir); err == nil {
			if sys, ok := st.Sys().(*syscall.Stat_t); ok {
				proc.User = p.userName(strconv.FormatUint(uint64(sys.Uid), 10))
			}
		}
		out = append(out, proc)
	}
	p.prev, p.prevAt = cur, now
	return out
}

// parseStat reads /proc/PID/stat. The name may contain spaces and parentheses,
// so the fields are counted from the last closing parenthesis.
func parseStat(s string) (Process, uint64, bool) {
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return Process{}, 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(s[:open]))
	f := strings.Fields(s[end+1:])
	if err != nil || len(f) < 22 {
		return Process{}, 0, false
	}
	num := func(i int) uint64 { v, _ := strconv.ParseUint(f[i], 10, 64); return v }
	return Process{
		PID: pid, Name: s[open+1 : end], State: f[0], Threads: int(num(17)),
		Start: num(19), Memory: num(21) * uint64(os.Getpagesize()),
	}, num(11) + num(12), true
}

func (p *Processes) userName(uid string) string {
	if n, ok := p.users[uid]; ok {
		return n
	}
	name := uid
	if u, err := user.LookupId(uid); err == nil {
		name = u.Username
	}
	p.users[uid] = name
	return name
}

var (
	ErrProtected = errors.New("this process is protected")
	ErrGone      = errors.New("the process has already exited")
)

// Signal sends TERM or KILL. start guards against a recycled PID.
func (p *Processes) Signal(pid int, start uint64, force bool) error {
	if pid <= 2 || pid == os.Getpid() {
		return ErrProtected
	}
	raw, err := os.ReadFile(filepath.Join(p.root, "proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return ErrGone
	}
	if cur, _, ok := parseStat(string(raw)); !ok || cur.Start != start {
		return ErrGone
	}
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(pid, sig)
}
