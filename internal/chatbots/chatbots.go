// Package chatbots runs Telegram bots that need no code: a greeting, buttons
// with ready answers, and a mailbox through which the owner talks to visitors.
//
// Unlike package bot, these bots talk to strangers. They know nothing about the
// Pi and can only send the texts that the owner wrote.
package chatbots

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const (
	maxBots    = 20
	maxAnswers = 50
	maxTrigger = 40
	maxText    = 3500
)

var (
	ErrTokenUsed = errors.New("this bot is already connected")
	ErrOtherBot  = errors.New("this token belongs to another bot")
	ErrBadText   = errors.New("a text is empty or too long")
	ErrTooMany   = errors.New("too many bots or answers")
	ErrUnknown   = errors.New("unknown bot")
)

type Answer struct {
	Trigger string `json:"trigger"` // the button, and the word that also brings the answer
	Text    string `json:"text"`
}

// Settings is what the owner edits.
type Settings struct {
	Enabled bool     `json:"enabled"`
	Welcome string   `json:"welcome"`
	Answers []Answer `json:"answers"`
	Mailbox bool     `json:"mailbox"` // pass other messages to the owner
}

type config struct {
	Settings
	Token    string `json:"token"`
	Username string `json:"username"`
	Lang     string `json:"lang"`
	Owner    int64  `json:"owner,omitempty"`
	Code     string `json:"code,omitempty"` // makes the first chat that sends it the owner
}

// View is a bot without its token.
type View struct {
	Settings
	ID       string `json:"id"`
	Username string `json:"username"`
	Paired   bool   `json:"paired"`
	Link     string `json:"link,omitempty"`
	Error    string `json:"error,omitempty"`
}

type running struct {
	cancel context.CancelFunc
	fault  string
}

type Manager struct {
	api  telegram.Client
	path string
	ctx  context.Context

	mu   sync.Mutex
	bots map[string]config // by the number of the bot
	live map[string]*running
}

// Open starts the saved bots; they stop when ctx ends.
func Open(ctx context.Context, dir string) (*Manager, error) {
	return open(ctx, dir, telegram.Client{})
}

func open(ctx context.Context, dir string, api telegram.Client) (*Manager, error) {
	m := &Manager{api: api, path: filepath.Join(dir, "chatbots.json"), ctx: ctx, bots: map[string]config{}, live: map[string]*running{}}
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
		m.restart(id)
	}
	return m, nil
}

func (m *Manager) List() []View {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []View{}
	for id, c := range m.bots {
		v := View{Settings: c.Settings, ID: id, Username: c.Username, Paired: c.Owner != 0}
		if c.Code != "" {
			v.Link = "https://t.me/" + c.Username + "?start=" + c.Code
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

func clean(s Settings) (Settings, error) {
	s.Welcome = strings.TrimSpace(s.Welcome)
	if s.Welcome == "" || utf8.RuneCountInString(s.Welcome) > maxText {
		return s, ErrBadText
	}
	if len(s.Answers) > maxAnswers {
		return s, ErrTooMany
	}
	out := []Answer{}
	seen := map[string]bool{}
	for _, a := range s.Answers {
		a.Trigger, a.Text = strings.Join(strings.Fields(a.Trigger), " "), strings.TrimSpace(a.Text)
		key := strings.ToLower(a.Trigger)
		if key == "" || a.Text == "" || seen[key] || utf8.RuneCountInString(a.Trigger) > maxTrigger || utf8.RuneCountInString(a.Text) > maxText {
			return s, fmt.Errorf("%w: %s", ErrBadText, a.Trigger)
		}
		seen[key] = true
		out = append(out, a)
	}
	s.Answers = out
	return s, nil
}

func (m *Manager) Add(ctx context.Context, token, lang string, s Settings) error {
	token = strings.TrimSpace(token)
	s, err := clean(s)
	if err != nil {
		return err
	}
	if m.Has(token) {
		return ErrTokenUsed
	}
	name, err := m.api.Check(ctx, token)
	if err != nil {
		return err
	}
	if lang != "en" {
		lang = "uz"
	}
	s.Enabled = true
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.bots) >= maxBots {
		return ErrTooMany
	}
	return m.set(telegram.BotID(token), config{Settings: s, Token: token, Username: name, Lang: lang, Code: rand.Text()})
}

// Update changes the settings. A new token is needed only after the old one was
// revoked in BotFather.
func (m *Manager) Update(ctx context.Context, id, token string, s Settings) error {
	s, err := clean(s)
	if err != nil {
		return err
	}
	if token = strings.TrimSpace(token); token != "" {
		if telegram.BotID(token) != id {
			return ErrOtherBot
		}
		if _, err := m.api.Check(ctx, token); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.bots[id]
	if !ok {
		return ErrUnknown
	}
	if token != "" {
		c.Token = token
	}
	c.Settings = s
	return m.set(id, c)
}

func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.bots[id]
	if !ok {
		return ErrUnknown
	}
	delete(m.bots, id)
	if err := m.save(); err != nil {
		m.bots[id] = old
		return err
	}
	m.restart(id)
	return nil
}

// set, save and restart need the lock.
func (m *Manager) set(id string, c config) error {
	old, had := m.bots[id]
	m.bots[id] = c
	if err := m.save(); err != nil {
		if delete(m.bots, id); had {
			m.bots[id] = old
		}
		return err
	}
	m.restart(id)
	return nil
}

func (m *Manager) save() error {
	raw, err := json.Marshal(m.bots)
	if err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.path)
}

func (m *Manager) restart(id string) {
	if r := m.live[id]; r != nil {
		r.cancel()
		delete(m.live, id)
	}
	c, ok := m.bots[id]
	if !ok || !c.Enabled {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	r := &running{cancel: cancel}
	m.live[id] = r
	go m.run(ctx, id, c, r)
}

func (m *Manager) run(ctx context.Context, id string, c config, r *running) {
	t := &talk{config: c, call: func(method string, params, into any) error { return m.api.Call(ctx, c.Token, method, params, into) }}
	t.pair = func(owner int64) error { return m.pair(id, owner) }
	t.setMenu()
	report := func(err error) {
		fault := telegram.Fault(err)
		m.mu.Lock()
		changed := r.fault != fault
		r.fault = fault
		m.mu.Unlock()
		if changed && err != nil {
			slog.Warn("chatbot", "bot", c.Username, "error", err)
		}
	}
	m.api.Poll(ctx, c.Token, report, func(u telegram.Update) {
		if u.Message != nil && u.Message.Chat.Type == "private" {
			t.handle(*u.Message)
		}
	})
}

// pair saves the owner without restarting the bot, which is reading messages.
func (m *Manager) pair(id string, owner int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.bots[id]
	if !ok {
		return ErrUnknown
	}
	old := c
	c.Owner, c.Code = owner, ""
	m.bots[id] = c
	if err := m.save(); err != nil {
		m.bots[id] = old
		return err
	}
	return nil
}
