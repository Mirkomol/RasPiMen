// Package store installs self-hosted apps from embedded Compose templates.
//
// Each app is a folder in apps/ with app.json and compose.yml. An installed app
// lives in <data>/apps/<id>, with all of its data in ./data next to the Compose
// file, so it can be backed up or managed by hand.
package store

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/run"
)

//go:embed apps
var catalog embed.FS

const projectPrefix = "raspimen-"

var (
	ErrUnknownApp   = errors.New("unknown app")
	ErrInstalled    = errors.New("the app is already installed")
	ErrNotInstalled = errors.New("the app is not installed")
	ErrPortBusy     = errors.New("the port is already in use")
	ErrBadValue     = errors.New("invalid setting")

	safeID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

type Text struct {
	UZ string `json:"uz"`
	EN string `json:"en"`
}

// Field is a setting asked before installation and stored in .env.
type Field struct {
	Key      string `json:"key"`
	Type     string `json:"type"` // port, text or password
	Label    Text   `json:"label"`
	Default  string `json:"default,omitempty"`
	Generate bool   `json:"generate,omitempty"` // empty passwords are generated
	Hidden   bool   `json:"hidden,omitempty"`   // internal secrets are not shown in the form
}

type App struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Icon        string  `json:"icon"`
	Category    string  `json:"category"`
	Description Text    `json:"description"`
	Website     string  `json:"website"`
	WebPort     string  `json:"webPort"` // a field key or a fixed port number
	WebScheme   string  `json:"webScheme,omitempty"`
	WebPath     string  `json:"webPath,omitempty"`
	FixedPorts  []int   `json:"fixedPorts,omitempty"` // ports the app needs besides the fields
	MinMemoryMB int     `json:"minMemoryMB"`
	Notes       *Text   `json:"notes,omitempty"`
	Fields      []Field `json:"fields"`
}

// Item is a catalog entry with its state on this machine.
type Item struct {
	App
	Installed bool   `json:"installed"`
	State     string `json:"state"` // running, partial, stopped or ""
	Port      string `json:"port"`
}

type Store struct {
	dir    string
	docker *docker.Client
	apps   map[string]App
	mu     sync.Mutex
}

func New(dataDir string, d *docker.Client) (*Store, error) {
	apps, err := load(catalog)
	if err != nil {
		return nil, err
	}
	return &Store{dir: filepath.Join(dataDir, "apps"), docker: d, apps: apps}, nil
}

func load(fsys fs.FS) (map[string]App, error) {
	files, err := fs.Glob(fsys, "apps/*/app.json")
	if err != nil {
		return nil, err
	}
	out := map[string]App{}
	for _, f := range files {
		raw, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		var a App
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&a); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if id := filepath.Base(filepath.Dir(f)); a.ID != id || !safeID.MatchString(id) {
			return nil, fmt.Errorf("%s: id must match the folder name", f)
		}
		out[a.ID] = a
	}
	return out, nil
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id) }

func (s *Store) installed(id string) bool {
	_, err := os.Stat(filepath.Join(s.path(id), "compose.yml"))
	return err == nil
}

func (s *Store) List(ctx context.Context) ([]Item, error) {
	states := map[string][2]int{} // project -> running, total
	containers, err := s.docker.Containers(ctx, false)
	if err != nil && !errors.Is(err, docker.ErrUnavailable) {
		return nil, err
	}
	for _, c := range containers {
		if strings.HasPrefix(c.Status, "Exited (0)") {
			continue // one-time init containers are expected to finish
		}
		n := states[c.Project]
		if c.State == "running" {
			n[0]++
		}
		n[1]++
		states[c.Project] = n
	}
	out := []Item{}
	for _, a := range s.apps {
		it := Item{App: a, Installed: s.installed(a.ID)}
		if it.Installed {
			n := states[projectPrefix+a.ID]
			switch {
			case n[0] == 0:
				it.State = "stopped"
			case n[0] < n[1]:
				it.State = "partial"
			default:
				it.State = "running"
			}
			it.Port = webPort(a, readEnv(filepath.Join(s.path(a.ID), ".env")))
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func webPort(a App, env map[string]string) string {
	if v, ok := env[a.WebPort]; ok {
		return v
	}
	return a.WebPort
}

func readEnv(path string) map[string]string {
	out := map[string]string{}
	raw, _ := os.ReadFile(path)
	for l := range strings.Lines(string(raw)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			out[k] = strings.Trim(v, "'")
		}
	}
	return out
}

// settings merges user values with saved ones, defaults and generated secrets.
func settings(a App, values, saved map[string]string) (env string, ports []int, err error) {
	var b strings.Builder
	ports = append(ports, a.FixedPorts...)
	for _, f := range a.Fields {
		v := values[f.Key]
		if f.Hidden {
			v = ""
		}
		if v == "" {
			v = saved[f.Key]
		}
		if v == "" {
			v = f.Default
		}
		if v == "" && f.Generate {
			v = strings.ToLower(rand.Text())
		}
		// Single quotes stop Compose from expanding "$" inside passwords.
		if v == "" || len(v) > 200 || strings.ContainsAny(v, "'\\\r\n\x00") {
			return "", nil, fmt.Errorf("%w: %s", ErrBadValue, f.Key)
		}
		if f.Type == "port" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				return "", nil, fmt.Errorf("%w: %s", ErrBadValue, f.Key)
			}
			ports = append(ports, n)
		}
		fmt.Fprintf(&b, "%s='%s'\n", f.Key, v)
	}
	return b.String(), ports, nil
}

func portFree(n int) bool {
	l, err := net.Listen("tcp", ":"+strconv.Itoa(n))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// Prepare validates the settings and writes the project folder.
func (s *Store) Prepare(id string, values map[string]string) (App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.apps[id]
	if !ok {
		return a, ErrUnknownApp
	}
	if s.installed(id) {
		return a, ErrInstalled
	}
	envPath := filepath.Join(s.path(id), ".env")
	// Data kept from an earlier installation still needs its old secrets.
	env, ports, err := settings(a, values, readEnv(envPath))
	if err != nil {
		return a, err
	}
	for _, p := range ports {
		if !portFree(p) {
			return a, fmt.Errorf("%w: %d", ErrPortBusy, p)
		}
	}
	if err := os.MkdirAll(s.path(id), 0o755); err != nil {
		return a, err
	}
	if err := os.WriteFile(envPath, []byte(env), 0o600); err != nil {
		return a, err
	}
	return a, s.writeCompose(id)
}

func (s *Store) writeCompose(id string) error {
	raw, err := catalog.ReadFile("apps/" + id + "/compose.yml")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.path(id), "compose.yml"), raw, 0o644)
}

func (s *Store) compose(ctx context.Context, out io.Writer, id string, args ...string) error {
	base := []string{"compose", "--ansi=never", "--progress=plain", "--project-name", projectPrefix + id,
		"--project-directory", s.path(id), "--file", filepath.Join(s.path(id), "compose.yml")}
	cmd := run.Command(ctx, "docker", append(base, args...)...)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

// Install starts a prepared app. After a failure the app is no longer marked as
// installed, so the user can fix the problem and try again.
func (s *Store) Install(ctx context.Context, out io.Writer, id string) error {
	err := s.compose(ctx, out, id, "up", "--detach")
	if err != nil {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		_ = s.compose(clean, out, id, "down")
		_ = os.Remove(filepath.Join(s.path(id), "compose.yml"))
	}
	return err
}

func (s *Store) check(id string) error {
	if _, ok := s.apps[id]; !ok {
		return ErrUnknownApp
	}
	if !s.installed(id) {
		return ErrNotInstalled
	}
	return nil
}

// Update pulls new images, applying the current template.
func (s *Store) Update(ctx context.Context, out io.Writer, id string) error {
	if err := s.check(id); err != nil {
		return err
	}
	if err := s.writeCompose(id); err != nil {
		return err
	}
	if err := s.compose(ctx, out, id, "pull"); err != nil {
		return err
	}
	return s.compose(ctx, out, id, "up", "--detach")
}

// Uninstall removes the containers. The data folder and settings stay unless
// purge is set.
func (s *Store) Uninstall(ctx context.Context, out io.Writer, id string, purge bool) error {
	if err := s.check(id); err != nil {
		return err
	}
	if err := s.compose(ctx, out, id, "down"); err != nil {
		return err
	}
	if purge {
		return os.RemoveAll(s.path(id))
	}
	return os.Remove(filepath.Join(s.path(id), "compose.yml"))
}

func (s *Store) Power(ctx context.Context, out io.Writer, id, action string) error {
	if err := s.check(id); err != nil {
		return err
	}
	switch action {
	case "start":
		return s.compose(ctx, out, id, "up", "--detach")
	case "stop", "restart":
		return s.compose(ctx, out, id, action)
	}
	return ErrBadValue
}

// Known reports whether an action can run, before a background job is created.
func (s *Store) Known(id string) error { return s.check(id) }

// Env returns the saved settings, so the user can look up generated passwords.
func (s *Store) Env(id string) (map[string]string, error) {
	if err := s.check(id); err != nil {
		return nil, err
	}
	env := readEnv(filepath.Join(s.path(id), ".env"))
	for _, f := range s.apps[id].Fields {
		if f.Hidden {
			delete(env, f.Key)
		}
	}
	return env, nil
}
