// Package keepers runs Telegram bots that each look after one container. Such a
// bot is meant for people who do not use the panel: it shows in plain words
// whether the program works, warns when it stops or keeps failing, and lets the
// people who were invited restart it. It can do nothing else on the Pi.
package keepers

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const (
	maxBots    = 20
	maxPeople  = 10
	inviteTime = 24 * time.Hour
)

var (
	ErrTokenUsed = errors.New("this bot is already connected")
	ErrTooMany   = errors.New("too many bots")
	ErrUnknown   = errors.New("unknown bot")
	ErrContainer = errors.New("there is no container with this name")

	// The bot follows the name, because Compose replaces containers on updates.
	namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
)

// Host is what these bots can see and do on the Pi; docker.Client provides it.
type Host interface {
	Containers(ctx context.Context, withStats bool) ([]docker.Container, error)
	Started(ctx context.Context, id string) (time.Time, error)
	Since(ctx context.Context, id string, after time.Time, limit int) ([]docker.Line, error)
	Do(ctx context.Context, id, action string) error
}

type person struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type config struct {
	Token     string    `json:"token"`
	Username  string    `json:"username"`
	Lang      string    `json:"lang"`
	Container string    `json:"container"`
	Auto      bool      `json:"auto"`           // repair without asking
	Paused    bool      `json:"paused"`         // stopped through the bot, so stopping is not a problem
	People    []person  `json:"people"`         // the first one can invite and remove the others
	Code      string    `json:"code,omitempty"` // lets one more person in
	Until     time.Time `json:"until"`          // end of an invitation; zero for the first person
}

func (c config) knows(id int64) bool {
	return slices.ContainsFunc(c.People, func(p person) bool { return p.ID == id })
}

func (c config) first(id int64) bool { return len(c.People) > 0 && c.People[0].ID == id }

// View is a bot without its token.
type View struct {
	ID        string   `json:"id"`
	Username  string   `json:"username"`
	Container string   `json:"container"`
	Auto      bool     `json:"auto"`
	People    []string `json:"people"`
	Link      string   `json:"link,omitempty"` // lets the first person in
	Error     string   `json:"error,omitempty"`
}

type running struct {
	cancel context.CancelFunc
	fault  string
}

type Manager struct {
	api   telegram.Client
	path  string
	ctx   context.Context
	host  Host
	every time.Duration

	mu   sync.Mutex
	bots map[string]config // by the number of the bot
	live map[string]*running
}

// Open starts the saved bots; they stop when ctx ends.
func Open(ctx context.Context, dir string, host Host) (*Manager, error) {
	return open(ctx, dir, host, telegram.Client{}, checkInterval)
}

func open(ctx context.Context, dir string, host Host, api telegram.Client, every time.Duration) (*Manager, error) {
	m := &Manager{api: api, path: filepath.Join(dir, "keepers.json"), ctx: ctx, host: host, every: every, bots: map[string]config{}, live: map[string]*running{}}
	raw, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &m.bots); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id := range m.bots {
		m.start(id)
	}
	return m, nil
}

func link(c config) string { return "https://t.me/" + c.Username + "?start=" + c.Code }

func (m *Manager) List() []View {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []View{}
	for id, c := range m.bots {
		v := View{ID: id, Username: c.Username, Container: c.Container, Auto: c.Auto, People: []string{}}
		for _, p := range c.People {
			v.People = append(v.People, p.Name)
		}
		if len(c.People) == 0 {
			v.Link = link(c)
		}
		if r := m.live[id]; r != nil {
			v.Error = r.fault
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// Has reports whether the bot with this token is one of ours.
func (m *Manager) Has(token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.bots[telegram.BotID(strings.TrimSpace(token))]
	return ok
}

func (m *Manager) Add(ctx context.Context, token, lang, container string) error {
	token = strings.TrimSpace(token)
	if !namePattern.MatchString(container) {
		return ErrContainer
	}
	if m.Has(token) {
		return ErrTokenUsed
	}
	if c, err := find(ctx, m.host, container); err != nil {
		return err
	} else if c == nil {
		return ErrContainer
	}
	name, err := m.api.Check(ctx, token)
	if err != nil {
		return err
	}
	if lang != "en" {
		lang = "uz"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.bots) >= maxBots {
		return ErrTooMany
	}
	id := telegram.BotID(token)
	if _, ok := m.bots[id]; ok {
		return ErrTokenUsed
	}
	next := maps.Clone(m.bots)
	next[id] = config{Token: token, Username: name, Lang: lang, Container: container, Code: rand.Text()}
	if err := m.save(next); err != nil {
		return err
	}
	m.start(id)
	return nil
}

func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.bots[id]; !ok {
		return ErrUnknown
	}
	next := maps.Clone(m.bots)
	delete(next, id)
	if err := m.save(next); err != nil {
		return err
	}
	if r := m.live[id]; r != nil {
		r.cancel()
		delete(m.live, id)
	}
	return nil
}

// save needs the lock.
func (m *Manager) save(bots map[string]config) error {
	raw, err := json.Marshal(bots)
	if err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.path); err != nil {
		return err
	}
	m.bots = bots
	return nil
}

func (m *Manager) get(id string) config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bots[id]
}

// edit changes a bot unless the function returns false.
func (m *Manager) edit(id string, change func(*config) bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.bots[id]
	c.People = slices.Clone(c.People)
	if !ok || !change(&c) {
		return false
	}
	next := maps.Clone(m.bots)
	next[id] = c
	if err := m.save(next); err != nil {
		slog.Error("keeper: cannot save", "error", err)
		return false
	}
	return true
}

// join lets a person in who opened the bot with a valid code.
func (m *Manager) join(id string, who person, code string) bool {
	return m.edit(id, func(c *config) bool {
		if c.Code == "" || subtle.ConstantTimeCompare([]byte(code), []byte(c.Code)) != 1 {
			return false
		}
		if !c.Until.IsZero() && time.Now().After(c.Until) || len(c.People) >= maxPeople || c.knows(who.ID) {
			return false
		}
		c.People = append(c.People, who)
		c.Code, c.Until = "", time.Time{}
		return true
	})
}

// start needs the lock.
func (m *Manager) start(id string) {
	ctx, cancel := context.WithCancel(m.ctx)
	r := &running{cancel: cancel}
	m.live[id] = r
	k := &keeper{m: m, id: id, token: m.bots[id].Token}
	go k.watch(ctx)
	go m.api.Poll(ctx, k.token, func(err error) {
		fault := telegram.Fault(err)
		m.mu.Lock()
		changed := r.fault != fault
		r.fault = fault
		m.mu.Unlock()
		if changed && err != nil {
			slog.Warn("keeper", "error", err)
		}
	}, func(u telegram.Update) { k.handle(ctx, u) })
}

// find returns nil if the container does not exist.
func find(ctx context.Context, host Host, name string) (*docker.Container, error) {
	list, err := host.Containers(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if c.Name == name {
			return &c, nil
		}
	}
	return nil, nil
}
