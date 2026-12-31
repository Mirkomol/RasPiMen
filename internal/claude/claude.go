// Package claude finds the Claude Code logins on the Pi, tells whether they still
// work and signs them in again. A login belongs either to a user of the Pi or to
// a container that keeps its own with CLAUDE_CONFIG_DIR.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/run"
)

const (
	statusTime = 30 * time.Second
	urlTime    = 30 * time.Second
	finishTime = time.Minute
	loginLimit = "600" // seconds after which a forgotten sign-in ends by itself

	// The script is fixed, nothing from outside goes into it.
	findInContainer = `[ -n "$CLAUDE_CONFIG_DIR" ] || exit 0; command -v claude || ls "$HOME/.local/bin/claude"`
)

var (
	ErrUnknown = errors.New("there is no such Claude login")
	ErrNoLink  = errors.New("claude did not give a sign-in link")
	ErrRefused = errors.New("claude did not accept the code")

	linkPattern = regexp.MustCompile(`https://[^\s\x00-\x1f"']*oauth/authorize[^\s\x00-\x1f"']*`)
)

// Account is one login.
type Account struct {
	ID       string // "user:name" or "container:name"
	Name     string
	LoggedIn bool
	Email    string
	Expires  time.Time // zero if unknown
	Err      error     // the state could not be read
}

// Session is a sign-in that waits for the code from the browser.
type Session interface {
	URL() string
	Finish(code string) error
	Close()
}

type Client struct {
	Docker *docker.Client
}

type target struct {
	id, name    string
	status      []string // runs claude
	interactive []string // runs claude with a terminal, for a limited time
}

func userTarget(name, home string) target {
	bin := filepath.Join(home, ".local", "bin", "claude")
	as := []string{"runuser", "-u", name, "--", "env", "HOME=" + home}
	return target{
		id: "user:" + name, name: name,
		status:      append(append([]string{}, as...), bin),
		interactive: append(append([]string{}, as...), "timeout", "--foreground", loginLimit, bin),
	}
}

func containerTarget(name, bin string) target {
	return target{
		id: "container:" + name, name: name,
		status:      []string{"docker", "exec", "--", name, bin},
		interactive: []string{"docker", "exec", "-it", "--", name, "timeout", "--foreground", loginLimit, bin},
	}
}

func (c Client) targets(ctx context.Context) []target {
	var out []target
	homes, _ := filepath.Glob("/home/*")
	for _, home := range append(homes, "/root") {
		if exists(filepath.Join(home, ".local", "bin", "claude")) && exists(filepath.Join(home, ".claude")) {
			out = append(out, userTarget(filepath.Base(home), home))
		}
	}
	if c.Docker == nil {
		return out
	}
	list, err := c.Docker.Containers(ctx, false)
	if err != nil {
		return out
	}
	for _, box := range list {
		if box.State != "running" {
			continue
		}
		found, err := run.Output(ctx, statusTime, "docker", "exec", "--", box.Name, "sh", "-c", findInContainer)
		if bin := strings.TrimSpace(found); err == nil && strings.HasPrefix(bin, "/") {
			out = append(out, containerTarget(box.Name, bin))
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Accounts reads the state of every login.
func (c Client) Accounts(ctx context.Context) []Account {
	var out []Account
	for _, t := range c.targets(ctx) {
		ctx, cancel := context.WithTimeout(ctx, statusTime)
		args := append(append([]string{}, t.status[1:]...), "auth", "status", "--json")
		// It exits with an error when nobody is signed in, but still answers.
		raw, err := run.Command(ctx, t.status[0], args...).Output()
		cancel()
		out = append(out, parseStatus(t, raw, err))
	}
	return out
}

func parseStatus(t target, raw []byte, failed error) Account {
	a := Account{ID: t.id, Name: t.name}
	var s struct {
		LoggedIn *bool  `json:"loggedIn"`
		Email    string `json:"email"`
		Expires  string `json:"loginExpiresAt"`
	}
	if err := json.Unmarshal(raw, &s); err != nil || s.LoggedIn == nil {
		if a.Err = failed; a.Err == nil {
			a.Err = errors.New("unexpected answer from claude")
		}
		return a
	}
	a.LoggedIn, a.Email = *s.LoggedIn, s.Email
	a.Expires, _ = time.Parse(time.RFC3339, s.Expires)
	return a
}

type session struct {
	url  string
	tty  *os.File
	done chan struct{} // closed when the command has ended
	err  error         // of the command, read after done
	stop func()
	once sync.Once

	mu  sync.Mutex
	out []byte
}

// Login starts a sign-in. The old login stays until the new one succeeds.
func (c Client) Login(ctx context.Context, id string) (Session, error) {
	for _, t := range c.targets(ctx) {
		if t.id == id {
			args := append(append([]string{}, t.interactive[1:]...), "auth", "login")
			return start(t.interactive[0], args...)
		}
	}
	return nil, ErrUnknown
}

func start(name string, args ...string) (*session, error) {
	cmd := run.Command(context.Background(), name, args...)
	// A wide terminal keeps the link in one piece.
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 2000, Rows: 50})
	if err != nil {
		return nil, err
	}
	s := &session{tty: tty, done: make(chan struct{}), stop: func() { _ = cmd.Process.Kill() }}
	link := make(chan string, 1)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := tty.Read(buf)
			s.mu.Lock()
			s.out = append(s.out, buf[:n]...)
			found := findLink(s.out)
			s.mu.Unlock()
			if found != "" {
				select {
				case link <- found:
				default:
				}
			}
			if err != nil {
				break
			}
		}
		s.err = cmd.Wait()
		close(s.done)
	}()
	select {
	case s.url = <-link:
		return s, nil
	case <-s.done:
	case <-time.After(urlTime):
	}
	s.Close()
	return nil, ErrNoLink
}

// findLink waits for the character after the link, so half a link is not taken.
func findLink(out []byte) string {
	at := linkPattern.FindIndex(out)
	if at == nil || at[1] == len(out) {
		return ""
	}
	return string(out[at[0]:at[1]])
}

func (s *session) URL() string { return s.url }

// Finish gives claude the code and waits for the result.
func (s *session) Finish(code string) error {
	defer s.Close()
	if _, err := s.tty.Write([]byte(code + "\r")); err != nil {
		return ErrRefused
	}
	select {
	case <-s.done:
		if s.err != nil {
			return ErrRefused
		}
		return nil
	case <-time.After(finishTime):
		return ErrRefused
	}
}

func (s *session) Close() {
	s.once.Do(func() {
		// Ctrl+C reaches claude inside a container too; killing docker alone would
		// leave it waiting there.
		_, _ = s.tty.Write([]byte{3})
		select {
		case <-s.done:
		case <-time.After(3 * time.Second):
			s.stop()
		}
		_ = s.tty.Close()
	})
}
