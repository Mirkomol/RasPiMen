// Package docker is a small client for the parts of the Docker Engine API that
// the panel needs. It avoids the full SDK and its large dependency tree.
package docker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/run"
)

const apiVersion = "v1.44" // Docker 25 and newer

var (
	ErrUnavailable = errors.New("docker is not installed or not running")
	ErrBadID       = errors.New("invalid container or image id")
	ErrBadAction   = errors.New("invalid container action")
	idPattern      = regexp.MustCompile(`^(sha256:)?[a-f0-9]{12,64}$`)
	actions        = map[string]bool{"start": true, "stop": true, "restart": true, "pause": true, "unpause": true}
)

type Port struct {
	Public  int    `json:"public"`
	Private int    `json:"private"`
	Type    string `json:"type"`
}

type Container struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Image   string  `json:"image"`
	State   string  `json:"state"`
	Status  string  `json:"status"`
	Project string  `json:"project"`
	Created int64   `json:"created"`
	Ports   []Port  `json:"ports"`
	CPU     float64 `json:"cpu"`
	Memory  uint64  `json:"memory"`

	// Where the Compose project was started from.
	ProjectDir   string   `json:"-"`
	ProjectFiles []string `json:"-"`
}

// Broken reports a container that tries to run but does not work.
func (c Container) Broken() bool {
	return c.State == "restarting" || c.State == "dead" || strings.Contains(c.Status, "(unhealthy)")
}

func (c Container) Healthy() bool { return c.State == "running" && !c.Broken() }

// ProjectStates tells for each Compose project whether it is running, partial or
// stopped. Projects without containers are missing.
func ProjectStates(list []Container) map[string]string {
	count := map[string][2]int{} // running, total
	for _, c := range list {
		if strings.HasPrefix(c.Status, "Exited (0)") {
			if _, ok := count[c.Project]; !ok {
				count[c.Project] = [2]int{}
			}
			continue // one-time init containers are expected to finish
		}
		n := count[c.Project]
		if c.State == "running" {
			n[0]++
		}
		n[1]++
		count[c.Project] = n
	}
	out := map[string]string{}
	for project, n := range count {
		switch {
		case n[0] == 0:
			out[project] = "stopped"
		case n[0] < n[1]:
			out[project] = "partial"
		default:
			out[project] = "running"
		}
	}
	return out
}

type Image struct {
	ID      string   `json:"id"`
	Tags    []string `json:"tags"`
	Size    int64    `json:"size"`
	Created int64    `json:"created"`
	InUse   bool     `json:"inUse"`
}

type cpuPoint struct{ container, system uint64 }

type Client struct {
	http *http.Client
	mu   sync.Mutex
	prev map[string]cpuPoint
}

func New(socket string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}
	return &Client{http: &http.Client{Transport: &http.Transport{DialContext: dial}}, prev: map[string]cpuPoint{}}
}

func (c *Client) do(ctx context.Context, method, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://docker/"+apiVersion+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EACCES) {
			return nil, ErrUnavailable
		}
		return nil, err
	}
	if res.StatusCode >= 400 {
		defer res.Body.Close()
		var body struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&body)
		if body.Message == "" {
			body.Message = res.Status
		}
		return nil, fmt.Errorf("docker: %s", body.Message)
	}
	return res, nil
}

func (c *Client) get(ctx context.Context, path string, into any) error {
	res, err := c.do(ctx, http.MethodGet, path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(into)
}

func (c *Client) call(ctx context.Context, method, path string) error {
	res, err := c.do(ctx, method, path)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

type apiContainer struct {
	ID      string `json:"Id"`
	Names   []string
	Image   string
	ImageID string
	State   string
	Status  string
	Created int64
	Labels  map[string]string
	Ports   []struct {
		PrivatePort, PublicPort int
		Type                    string
	}
}

// Containers lists all containers; withStats adds CPU and memory use.
func (c *Client) Containers(ctx context.Context, withStats bool) ([]Container, error) {
	var raw []apiContainer
	if err := c.get(ctx, "/containers/json?all=1", &raw); err != nil {
		return nil, err
	}
	out := make([]Container, len(raw))
	var wg sync.WaitGroup
	for i, r := range raw {
		out[i] = Container{
			ID: r.ID, Image: r.Image, State: r.State, Status: r.Status, Created: r.Created,
			Project: r.Labels["com.docker.compose.project"], Ports: []Port{},
		}
		out[i].ProjectDir = r.Labels["com.docker.compose.project.working_dir"]
		if files := r.Labels["com.docker.compose.project.config_files"]; files != "" {
			out[i].ProjectFiles = strings.Split(files, ",")
		}
		if len(r.Names) > 0 {
			out[i].Name = strings.TrimPrefix(r.Names[0], "/")
		}
		seen := map[Port]bool{}
		for _, p := range r.Ports { // IPv4 and IPv6 bindings are listed separately
			port := Port{p.PublicPort, p.PrivatePort, p.Type}
			if p.PublicPort != 0 && !seen[port] {
				seen[port] = true
				out[i].Ports = append(out[i].Ports, port)
			}
		}
		if withStats && r.State == "running" {
			wg.Go(func() { out[i].CPU, out[i].Memory = c.stats(ctx, r.ID) })
		}
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

type apiStats struct {
	CPU struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64  `json:"system_cpu_usage"`
		Online float64 `json:"online_cpus"`
	} `json:"cpu_stats"`
	Mem struct {
		Usage uint64            `json:"usage"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
}

func (c *Client) stats(ctx context.Context, id string) (cpu float64, mem uint64) {
	var s apiStats
	// one-shot skips Docker's own one second wait; the delta is computed here.
	if err := c.get(ctx, "/containers/"+id+"/stats?stream=false&one-shot=true", &s); err != nil {
		return 0, 0
	}
	cur := cpuPoint{s.CPU.Usage.Total, s.CPU.System}
	c.mu.Lock()
	old, ok := c.prev[id]
	c.prev[id] = cur
	c.mu.Unlock()
	if ok && cur.system > old.system && cur.container >= old.container {
		cpu = float64(cur.container-old.container) / float64(cur.system-old.system) * s.CPU.Online * 100
	}
	mem = s.Mem.Usage
	if cache := s.Mem.Stats["inactive_file"]; cache < mem {
		mem -= cache
	}
	return cpu, mem
}

func (c *Client) Do(ctx context.Context, id, action string) error {
	if !idPattern.MatchString(id) {
		return ErrBadID
	}
	if !actions[action] {
		return ErrBadAction
	}
	return c.call(ctx, http.MethodPost, "/containers/"+id+"/"+action)
}

// Remove deletes a stopped container and keeps its volumes. Docker itself
// refuses to remove a running one.
func (c *Client) Remove(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return ErrBadID
	}
	return c.call(ctx, http.MethodDelete, "/containers/"+id)
}

func (c *Client) Images(ctx context.Context) ([]Image, error) {
	var raw []struct {
		ID       string `json:"Id"`
		RepoTags []string
		Size     int64
		Created  int64
	}
	if err := c.get(ctx, "/images/json", &raw); err != nil {
		return nil, err
	}
	var used []apiContainer
	if err := c.get(ctx, "/containers/json?all=1", &used); err != nil {
		return nil, err
	}
	inUse := map[string]bool{}
	for _, u := range used {
		inUse[u.ImageID] = true
	}
	out := []Image{}
	for _, r := range raw {
		if r.RepoTags == nil {
			r.RepoTags = []string{}
		}
		out = append(out, Image{r.ID, r.RepoTags, r.Size, r.Created, inUse[r.ID]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out, nil
}

func (c *Client) RemoveImage(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return ErrBadID
	}
	return c.call(ctx, http.MethodDelete, "/images/"+id)
}

// Usage measures one running container for a second.
func (c *Client) Usage(ctx context.Context, id string) (cpu float64, mem uint64) {
	if !idPattern.MatchString(id) {
		return 0, 0
	}
	c.stats(ctx, id)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
	}
	return c.stats(ctx, id)
}

// Started tells when the container was last started.
func (c *Client) Started(ctx context.Context, id string) (time.Time, error) {
	if !idPattern.MatchString(id) {
		return time.Time{}, ErrBadID
	}
	var info struct{ State struct{ StartedAt time.Time } }
	err := c.get(ctx, "/containers/"+id+"/json", &info)
	return info.State.StartedAt, err
}

// Line is one line of a log and the time when Docker received it.
type Line struct {
	Time time.Time
	Text string
}

// Since returns what the container wrote after a moment, at most the last limit lines.
func (c *Client) Since(ctx context.Context, id string, after time.Time, limit int) ([]Line, error) {
	var out []Line
	err := c.logs(ctx, id, fmt.Sprintf("timestamps=1&since=%d.%09d&tail=%d", after.Unix(), after.Nanosecond(), limit), func(l string) error {
		stamp, text, _ := strings.Cut(l, " ")
		if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil && at.After(after) {
			out = append(out, Line{at, text})
		}
		return nil
	})
	return out, err
}

// Logs follows a container's combined stdout and stderr.
func (c *Client) Logs(ctx context.Context, id string, emit func(string) error) error {
	return c.logs(ctx, id, "follow=1&tail=300", emit)
}

// Tail returns the last lines of a container's output.
func (c *Client) Tail(ctx context.Context, id string, lines int) ([]string, error) {
	var out []string
	err := c.logs(ctx, id, fmt.Sprintf("tail=%d", lines), func(l string) error {
		out = append(out, l)
		return nil
	})
	return out, err
}

func (c *Client) logs(ctx context.Context, id, query string, emit func(string) error) error {
	if !idPattern.MatchString(id) {
		return ErrBadID
	}
	var info struct{ Config struct{ Tty bool } }
	if err := c.get(ctx, "/containers/"+id+"/json", &info); err != nil {
		return err
	}
	res, err := c.do(ctx, http.MethodGet, "/containers/"+id+"/logs?stdout=1&stderr=1&"+query)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var src io.Reader = res.Body
	if !info.Config.Tty {
		src = &demux{r: res.Body}
	}
	return run.ScanLines(src, emit)
}

// demux strips the 8-byte frame headers Docker adds for containers without a TTY.
type demux struct {
	r    io.Reader
	left uint32
}

func (d *demux) Read(p []byte) (int, error) {
	for d.left == 0 {
		var h [8]byte
		if _, err := io.ReadFull(d.r, h[:]); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				err = io.EOF
			}
			return 0, err
		}
		d.left = binary.BigEndian.Uint32(h[4:])
	}
	if uint64(len(p)) > uint64(d.left) {
		p = p[:d.left]
	}
	n, err := d.r.Read(p)
	d.left -= uint32(n)
	return n, err
}
