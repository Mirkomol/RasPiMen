package bot

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/services"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
)

// Snapshot is the state of the Pi at one moment.
type Snapshot struct {
	Info       sysinfo.Info
	Sample     *sysinfo.Sample
	MaxTemp    float64 // of the last 24 hours, 0 if unknown
	Containers []docker.Container
	DockerErr  error
	Services   []services.Service
}

func (s Snapshot) failed() []string {
	var out []string
	for _, u := range s.Services {
		if u.Active == "failed" {
			out = append(out, strings.TrimSuffix(u.Unit, ".service"))
		}
	}
	return out
}

// dockerDown is false on a Pi that does not use Docker.
func (s Snapshot) dockerDown() bool {
	if s.DockerErr == nil {
		return false
	}
	for _, u := range s.Services {
		if u.Unit == "docker.service" {
			return u.Startup == "enabled"
		}
	}
	return false
}

// broken reports a container that tries to run but does not work.
func broken(c docker.Container) bool {
	return c.State == "restarting" || c.State == "dead" || strings.Contains(c.Status, "(unhealthy)")
}

func healthy(c docker.Container) bool { return c.State == "running" && !broken(c) }

// watcher turns snapshots into warnings. A change counts only when two checks in
// a row agree, so short spikes and normal restarts stay quiet.
type watcher struct {
	active map[string]string // problem -> name shown when it ends
	streak map[string]int    // checks in a row that disagree with active
	up     map[string]int    // container -> checks in a row that found it working
}

func newWatcher() *watcher {
	return &watcher{active: map[string]string{}, streak: map[string]int{}, up: map[string]int{}}
}

type problem struct {
	warning, solved string
	container       string // its ID, for the buttons
}

// over applies a lower limit to a problem that is already known, which avoids
// repeated messages around the limit.
func (w *watcher) over(key string, value, raise, clear float64) bool {
	if _, known := w.active[key]; known {
		return value >= clear
	}
	return value >= raise
}

func (w *watcher) problems(s Snapshot, lang string) map[string]problem {
	out := map[string]problem{}
	add := func(key, message string, args ...any) {
		out[key] = problem{"🔴 " + fmt.Sprintf(text(lang, message), args...), "🟢 " + fmt.Sprintf(text(lang, message+"_ok"), args[:min(1, len(args))]...), ""}
	}
	if s.dockerDown() {
		add("docker", "docker_down")
	}
	for _, c := range s.Containers {
		switch {
		case broken(c), c.State == "exited" && w.up[c.Name] >= 2:
			key := "container/" + c.Name
			add(key, "container_down", c.Name, c.Status)
			p := out[key]
			p.container = c.ID
			out[key] = p
		}
	}
	for _, name := range s.failed() {
		add("service/"+name, "service_failed", name)
	}
	for _, d := range s.Info.Disks {
		if key := "disk/" + d.Mount; d.Total > 0 && w.over(key, share(d.Used, d.Total), 90, 87) {
			add(key, "disk_full", d.Mount, share(d.Used, d.Total))
		}
	}
	if m := s.Sample; m != nil {
		if m.Temp != nil && w.over("temp", *m.Temp, 80, 75) {
			add("temp", "hot", *m.Temp)
		}
		if m.MemTotal > 0 && w.over("memory", share(m.MemUsed, m.MemTotal), 95, 90) {
			add("memory", "memory_full", share(m.MemUsed, m.MemTotal))
		}
	}
	if s.Info.Throttle != nil && s.Info.Throttle.UnderVoltage {
		add("power", "under_voltage")
	}
	return out
}

func (w *watcher) check(s Snapshot, lang string) []reply {
	now := w.problems(s, lang)
	exists := map[string]bool{}
	for _, c := range s.Containers {
		exists["container/"+c.Name] = true
		if healthy(c) {
			w.up[c.Name]++
		}
	}
	var out []reply
	for key, p := range now {
		if _, known := w.active[key]; known {
			delete(w.streak, key)
			continue
		}
		if w.streak[key]++; w.streak[key] >= 2 {
			delete(w.streak, key)
			w.active[key] = p.solved
			warning := reply{text: p.warning}
			if p.container != "" {
				warning.buttons = [][]button{actionButtons(lang, p.container)}
			}
			out = append(out, warning)
		}
	}
	for key := range w.streak {
		_, bad := now[key]
		if _, known := w.active[key]; !bad && !known {
			delete(w.streak, key)
		}
	}
	for key, solved := range w.active {
		if _, bad := now[key]; bad {
			continue
		}
		if strings.HasPrefix(key, "container/") {
			if s.DockerErr != nil {
				continue // unknown while Docker is down
			}
			if !exists[key] { // removed on purpose
				delete(w.active, key)
				delete(w.streak, key)
				delete(w.up, strings.TrimPrefix(key, "container/"))
				continue
			}
		}
		if w.streak[key]++; w.streak[key] >= 2 {
			delete(w.streak, key)
			delete(w.active, key)
			out = append(out, reply{text: solved})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].text < out[j].text })
	return out
}

func share(part, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) / float64(total) * 100
}
