// Package projects runs the owner's own Docker projects: a Git repository, a
// folder that is already on the Pi, or a pasted Compose file. Compose projects
// that were started by hand are found through Docker and can be managed too.
package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/run"
)

const reserved = "raspimen-" // projects of the app store

var (
	ErrBadName      = errors.New("invalid project name")
	ErrBadURL       = errors.New("the address must look like https://github.com/user/repository, without a password")
	ErrBadVariable  = errors.New("invalid name of the token setting")
	ErrBadPort      = errors.New("invalid port")
	ErrBadSource    = errors.New("invalid project source")
	ErrExists       = errors.New("a project with this name already exists")
	ErrFolderExists = errors.New("files of an earlier project with this name are still on the Pi")
	ErrNoFiles      = errors.New("no Compose file, Dockerfile, Python or Node.js program found")
	ErrUnknown      = errors.New("unknown project")
	ErrNotManaged   = errors.New("this project was not added in RasPiMen")
	ErrBadAction    = errors.New("invalid project action")

	namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	envPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	portPattern = regexp.MustCompile(`^[0-9]{1,5}(:[0-9]{1,5})?$`)

	composeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}
)

// New describes a project to add.
type New struct {
	Name    string `json:"name"`
	Source  string `json:"source"`  // git, folder or compose
	URL     string `json:"url"`     // git
	Dir     string `json:"dir"`     // folder
	Compose string `json:"compose"` // compose
	Env     string `json:"env"`     // git and compose: content of .env
	Port    string `json:"port"`    // used only when there is no Compose file

	// A Telegram bot also has a token, which is written to .env. The caller checks
	// it and fills in Bot, the user name.
	Token    string `json:"token"`
	Variable string `json:"variable"`
	Bot      string `json:"-"`
}

type project struct {
	Source string   `json:"source"`
	URL    string   `json:"url,omitempty"`
	Dir    string   `json:"dir"`
	Files  []string `json:"files"` // Compose files
	Bot    string   `json:"bot,omitempty"`
}

type Container struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

type Item struct {
	Name       string      `json:"name"`
	Source     string      `json:"source"` // git, folder, compose or found
	URL        string      `json:"url,omitempty"`
	Bot        string      `json:"bot,omitempty"` // user name of the Telegram bot
	Dir        string      `json:"dir"`
	Env        string      `json:"env,omitempty"` // path of .env if there is one
	Managed    bool        `json:"managed"`       // added here, so it can be removed here
	Updatable  bool        `json:"updatable"`     // its Compose files can be read
	State      string      `json:"state"`         // running, partial or stopped
	Containers []Container `json:"containers"`
	Ports      []int       `json:"ports"`
}

type Projects struct {
	dir    string // <data>/projects
	docker *docker.Client
	mu     sync.Mutex // guards the registry file
}

func Open(dataDir string, d *docker.Client) *Projects {
	return &Projects{dir: filepath.Join(dataDir, "projects"), docker: d}
}

func (p *Projects) registry() string { return filepath.Join(p.dir, "projects.json") }

// folder is where the files of a cloned or pasted project live.
func (p *Projects) folder(name string) string { return filepath.Join(p.dir, name) }

func (p *Projects) load() (map[string]project, error) {
	out := map[string]project{}
	raw, err := os.ReadFile(p.registry())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return out, json.Unmarshal(raw, &out)
}

// change edits the registry; a nil project removes the entry.
func (p *Projects) change(name string, entry *project) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	all, err := p.load()
	if err != nil {
		return err
	}
	if entry == nil {
		delete(all, name)
	} else {
		all[name] = *entry
	}
	raw, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	tmp := p.registry() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.registry())
}

// all joins the saved projects with those that Docker knows.
func (p *Projects) all(ctx context.Context) (map[string]project, []docker.Container, error) {
	p.mu.Lock()
	saved, err := p.load()
	p.mu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	containers, err := p.docker.Containers(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	for _, c := range containers {
		if _, known := saved[c.Project]; known || c.Project == "" || strings.HasPrefix(c.Project, reserved) {
			continue
		}
		saved[c.Project] = project{Source: "found", Dir: c.ProjectDir, Files: c.ProjectFiles}
	}
	return saved, containers, nil
}

func (p *Projects) List(ctx context.Context) ([]Item, error) {
	all, containers, err := p.all(ctx)
	if err != nil {
		return nil, err
	}
	states := docker.ProjectStates(containers)
	out := []Item{}
	for name, e := range all {
		it := Item{
			Name: name, Source: e.Source, URL: e.URL, Bot: e.Bot, Dir: e.Dir, Managed: e.Source != "found", Updatable: readable(e.Files),
			State: states[name], Containers: []Container{}, Ports: []int{},
		}
		if it.State == "" {
			it.State = "stopped"
		}
		if env := filepath.Join(e.Dir, ".env"); e.Dir != "" && isFile(env) {
			it.Env = env
		}
		for _, c := range containers {
			if c.Project != name {
				continue
			}
			it.Containers = append(it.Containers, Container{c.ID, c.Name, c.State})
			for _, port := range c.Ports {
				if port.Type == "tcp" && !slices.Contains(it.Ports, port.Public) {
					it.Ports = append(it.Ports, port.Public)
				}
			}
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func readable(files []string) bool {
	return len(files) > 0 && !slices.ContainsFunc(files, func(f string) bool { return !isFile(f) })
}

func composeFile(dir string) string {
	for _, n := range composeNames {
		if f := filepath.Join(dir, n); isFile(f) {
			return f
		}
	}
	return ""
}

func validate(in New) error {
	if !namePattern.MatchString(in.Name) || strings.HasPrefix(in.Name, reserved) {
		return ErrBadName
	}
	if in.Port != "" && !portPattern.MatchString(in.Port) {
		return ErrBadPort
	}
	if in.Token != "" && !envPattern.MatchString(in.Variable) {
		return ErrBadVariable
	}
	switch in.Source {
	case "git":
		u, err := url.Parse(in.URL)
		// Git would save a password from the address on the disk and show it in errors.
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") == "" || u.RawQuery != "" {
			return ErrBadURL
		}
	case "folder":
		if !filepath.IsAbs(in.Dir) {
			return ErrNoFiles
		}
		if !runnable(in.Dir) {
			return ErrNoFiles
		}
	case "compose":
		if strings.TrimSpace(in.Compose) == "" {
			return ErrNoFiles
		}
	default:
		return ErrBadSource
	}
	return nil
}

// Check reports problems before a background job is created.
func (p *Projects) Check(ctx context.Context, in New) error {
	if err := validate(in); err != nil {
		return err
	}
	all, _, err := p.all(ctx)
	if err != nil {
		return err
	}
	if _, ok := all[in.Name]; ok {
		return ErrExists
	}
	if in.Source != "folder" {
		if _, err := os.Lstat(p.folder(in.Name)); err == nil {
			return fmt.Errorf("%w: %s", ErrFolderExists, p.folder(in.Name))
		}
	}
	return nil
}

// Add fetches the files and starts the project. If only the start fails, the
// project stays in the list, so the owner can correct its files and update it.
func (p *Projects) Add(ctx context.Context, out io.Writer, in New) error {
	if err := p.Check(ctx, in); err != nil {
		return err
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	entry, err := p.fetch(ctx, out, in)
	if err != nil {
		if in.Source != "folder" { // Check made sure that the folder did not exist before
			_ = os.RemoveAll(p.folder(in.Name))
		}
		return err
	}
	if err := p.change(in.Name, &entry); err != nil {
		return err
	}
	return p.up(ctx, out, in.Name, entry)
}

func (p *Projects) fetch(ctx context.Context, out io.Writer, in New) (project, error) {
	entry := project{Source: in.Source, Bot: in.Bot, Dir: p.folder(in.Name)}
	switch in.Source {
	case "folder":
		entry.Dir = filepath.Clean(in.Dir)
	case "git":
		entry.URL = in.URL
		if err := git(ctx, out, "clone", "--depth=1", "--", in.URL, entry.Dir); err != nil {
			return entry, fmt.Errorf("git clone: %w", err)
		}
	case "compose":
		if err := os.Mkdir(entry.Dir, 0o755); err != nil {
			return entry, err
		}
		if err := os.WriteFile(filepath.Join(entry.Dir, "compose.yml"), []byte(in.Compose), 0o644); err != nil {
			return entry, err
		}
	}
	if in.Source != "folder" {
		// An empty file lets the owner add settings later.
		if env := filepath.Join(entry.Dir, ".env"); in.Env != "" || !isFile(env) {
			if err := os.WriteFile(env, []byte(in.Env), 0o600); err != nil {
				return entry, err
			}
		}
	}
	if !runnable(entry.Dir) {
		return entry, ErrNoFiles
	}
	if in.Token != "" {
		if err := writeToken(filepath.Join(entry.Dir, ".env"), in.Variable, in.Token); err != nil {
			return entry, err
		}
	}
	file := composeFile(entry.Dir)
	if file == "" {
		// Kept outside the project, so that its own files stay as they are.
		file = p.folder(in.Name) + ".compose.yml"
		if err := os.WriteFile(file, []byte(generated(entry.Dir, in.Port)), 0o644); err != nil {
			return entry, err
		}
	}
	entry.Files = []string{file}
	return entry, nil
}

func writeToken(path, key, token string) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.WriteFile(path, []byte(setEnv(string(old), key, token)), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600) // an existing file keeps its old rights
}

func git(ctx context.Context, out io.Writer, args ...string) error {
	cmd := run.Command(ctx, "git", args...)
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0") // a private repository fails instead of waiting for a password
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

func composeArgs(name string, e project, args ...string) []string {
	base := []string{"compose", "--ansi=never", "--progress=plain", "--project-name", name}
	if len(e.Files) > 0 {
		base = append(base, "--project-directory", e.Dir)
		for _, f := range e.Files {
			base = append(base, "--file", f)
		}
	}
	return append(base, args...)
}

func compose(ctx context.Context, out io.Writer, name string, e project, args ...string) error {
	cmd := run.Command(ctx, "docker", composeArgs(name, e, args...)...)
	cmd.Dir = "/" // no Compose file here, so without --file Compose uses the labels of the containers
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker compose %s: %w", args[0], err)
	}
	return nil
}

func (p *Projects) up(ctx context.Context, out io.Writer, name string, e project) error {
	return compose(ctx, out, name, e, "up", "--detach", "--build")
}

func (p *Projects) find(ctx context.Context, name string) (project, error) {
	all, _, err := p.all(ctx)
	if err != nil {
		return project{}, err
	}
	e, ok := all[name]
	if !ok {
		return e, ErrUnknown
	}
	return e, nil
}

// Known reports whether an action can run, before a background job is created.
func (p *Projects) Known(ctx context.Context, name, action string) error {
	e, err := p.find(ctx, name)
	switch {
	case err != nil:
		return err
	case action == "remove" && e.Source == "found":
		return ErrNotManaged
	case action == "update" && !readable(e.Files):
		return ErrNoFiles
	case !slices.Contains([]string{"start", "stop", "restart", "update", "remove"}, action):
		return ErrBadAction
	}
	return nil
}

// Do starts, stops, restarts or updates a project. An update first downloads and
// builds everything, so a failure leaves the running containers alone.
func (p *Projects) Do(ctx context.Context, out io.Writer, name, action string) error {
	if err := p.Known(ctx, name, action); err != nil {
		return err
	}
	e, err := p.find(ctx, name)
	if err != nil {
		return err
	}
	switch action {
	case "stop", "restart":
		return compose(ctx, out, name, project{}, action)
	case "start":
		if e.Source == "found" || !readable(e.Files) {
			return compose(ctx, out, name, project{}, "start")
		}
		return p.up(ctx, out, name, e)
	case "update":
		if e.Source == "git" {
			if err := git(ctx, out, "-C", e.Dir, "pull", "--ff-only"); err != nil {
				return fmt.Errorf("git pull: %w", err)
			}
		}
		for _, args := range [][]string{{"pull", "--ignore-buildable"}, {"build", "--pull"}} {
			if err := compose(ctx, out, name, e, args...); err != nil {
				return err
			}
		}
		return compose(ctx, out, name, e, "up", "--detach")
	}
	return ErrBadAction
}

// Remove deletes the containers. purge also deletes the files, but never those
// of a folder that the owner made.
func (p *Projects) Remove(ctx context.Context, out io.Writer, name string, purge bool) error {
	if err := p.Known(ctx, name, "remove"); err != nil {
		return err
	}
	e, err := p.find(ctx, name)
	if err != nil {
		return err
	}
	if err := compose(ctx, out, name, project{}, "down"); err != nil {
		return err
	}
	return p.forget(name, e, purge)
}

func (p *Projects) forget(name string, e project, purge bool) error {
	if purge && e.Source != "folder" && namePattern.MatchString(name) {
		if err := os.RemoveAll(p.folder(name)); err != nil {
			return err
		}
	}
	if err := os.Remove(p.folder(name) + ".compose.yml"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return p.change(name, nil)
}
