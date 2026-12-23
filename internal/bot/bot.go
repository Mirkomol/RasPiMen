// Package bot is a Telegram bot that reports the state of the Pi to its owner
// and warns about problems. It is read-only: it cannot change anything.
//
// It lives in the panel and not in a container, so that it can also report that
// Docker itself has stopped.
package bot

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	checkInterval = 30 * time.Second
	retryDelay    = 10 * time.Second
	maxPending    = 50
	bootWindow    = 10 * 60 // seconds of uptime in which a start counts as a boot
)

var (
	ErrBadToken    = errors.New("telegram rejected the bot token")
	ErrUnreachable = errors.New("cannot reach Telegram")

	tokenPattern = regexp.MustCompile(`^[0-9]{5,20}:[A-Za-z0-9_-]{30,60}$`)
)

type config struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	Lang     string `json:"lang"`
	Code     string `json:"code,omitempty"` // pairs the first chat, then it is cleared
	Chat     int64  `json:"chat,omitempty"` // the only chat that gets answers
}

// Status is what the interface shows. The token never leaves the Pi.
type Status struct {
	Connected bool   `json:"connected"`
	Paired    bool   `json:"paired"`
	Username  string `json:"username"`
	Link      string `json:"link,omitempty"`  // opens the bot and pairs it
	Error     string `json:"error,omitempty"` // conflict, bad_token or offline
}

type Bot struct {
	api  string // changed in tests
	path string
	read func(context.Context) Snapshot

	mu     sync.Mutex
	cfg    config
	fault  string
	wake   chan struct{}      // the configuration changed
	cancel context.CancelFunc // stops the running poll

	pending []string // warnings that wait for the network; used only by monitor
}

// Open loads the saved bot. read returns the current state of the Pi.
func Open(dir string, read func(context.Context) Snapshot) (*Bot, error) {
	b := &Bot{api: "https://api.telegram.org", path: filepath.Join(dir, "telegram.json"), read: read, wake: make(chan struct{}, 1)}
	raw, err := os.ReadFile(b.path)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	return b, json.Unmarshal(raw, &b.cfg)
}

func (b *Bot) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := Status{Connected: b.cfg.Token != "", Paired: b.cfg.Chat != 0, Username: b.cfg.Username, Error: b.fault}
	if b.cfg.Code != "" {
		s.Link = "https://t.me/" + b.cfg.Username + "?start=" + b.cfg.Code
	}
	return s
}

// Connect checks the token with Telegram and waits for the owner to press Start.
func (b *Bot) Connect(ctx context.Context, token, lang string) error {
	token = strings.TrimSpace(token)
	if !tokenPattern.MatchString(token) {
		return ErrBadToken
	}
	var me struct{ Username string }
	if err := b.call(ctx, token, "getMe", nil, &me); err != nil {
		if isCode(err, 401) || isCode(err, 404) {
			return ErrBadToken
		}
		slog.Warn("telegram", "error", err)
		return ErrUnreachable
	}
	if lang != "en" {
		lang = "uz"
	}
	return b.replace(config{Token: token, Username: me.Username, Lang: lang, Code: rand.Text()})
}

// Disconnect forgets the token and the owner.
func (b *Bot) Disconnect() error { return b.replace(config{}) }

func (b *Bot) replace(c config) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.save(c); err != nil {
		return err
	}
	b.fault = ""
	if b.cancel != nil {
		b.cancel()
	}
	select {
	case b.wake <- struct{}{}:
	default:
	}
	return nil
}

// save needs the lock.
func (b *Bot) save(c config) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := b.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, b.path); err != nil {
		return err
	}
	b.cfg = c
	return nil
}

func (b *Bot) current() config {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// Run answers messages and watches the Pi until ctx ends.
func (b *Bot) Run(ctx context.Context) {
	go b.monitor(ctx)
	for ctx.Err() == nil {
		b.mu.Lock()
		cfg := b.cfg
		poll, cancel := context.WithCancel(ctx)
		b.cancel = cancel
		b.mu.Unlock()
		if cfg.Token != "" {
			b.poll(poll, cfg.Token)
		}
		select {
		case <-ctx.Done():
		case <-b.wake:
		}
		cancel()
	}
}

type update struct {
	ID      int64 `json:"update_id"`
	Message *struct {
		Text string
		Chat struct {
			ID   int64
			Type string
		}
	}
}

// poll returns when its context ends.
func (b *Bot) poll(ctx context.Context, token string) {
	var offset int64
	for ctx.Err() == nil {
		var updates []update
		err := b.call(ctx, token, "getUpdates", map[string]any{
			"offset": offset, "timeout": 50, "allowed_updates": []string{"message"},
		}, &updates)
		if ctx.Err() != nil {
			return
		}
		b.report(err)
		if err != nil {
			sleep(ctx, retryDelay)
			continue
		}
		for _, u := range updates {
			offset = u.ID + 1
			if u.Message != nil && u.Message.Chat.Type == "private" {
				b.answer(ctx, token, u.Message.Chat.ID, u.Message.Text)
			}
		}
	}
}

// report keeps the reason for the interface and logs it once.
func (b *Bot) report(err error) {
	fault := ""
	switch {
	case err == nil:
	case isCode(err, 401), isCode(err, 404):
		fault = "bad_token"
	case isCode(err, 409):
		fault = "conflict" // another program reads the messages of this bot
	default:
		fault = "offline"
	}
	b.mu.Lock()
	changed := b.fault != fault
	b.fault = fault
	b.mu.Unlock()
	if changed && err != nil {
		slog.Warn("telegram", "error", err)
	}
}

// pair makes the chat the owner if it sent the code from the panel.
func (b *Bot) pair(token string, chat int64, text string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	code, ok := strings.CutPrefix(text, "/start ")
	c := b.cfg
	if !ok || c.Token != token || c.Code == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(code)), []byte(c.Code)) != 1 {
		return false
	}
	c.Chat, c.Code = chat, ""
	if err := b.save(c); err != nil {
		slog.Error("telegram: cannot save the owner", "error", err)
		return false
	}
	return true
}

// answer ignores everybody except the owner.
func (b *Bot) answer(ctx context.Context, token string, chat int64, message string) {
	var out string
	if b.pair(token, chat, message) {
		lang := b.current().Lang
		out = text(lang, "hello")
		_ = b.call(ctx, token, "setMyCommands", map[string]any{"commands": []map[string]string{
			{"command": "status", "description": text(lang, "cmd_status")},
			{"command": "docker", "description": text(lang, "cmd_docker")},
			{"command": "services", "description": text(lang, "cmd_services")},
		}}, nil)
	} else {
		cfg := b.current()
		if cfg.Chat == 0 || cfg.Chat != chat || cfg.Token != token {
			return
		}
		out = respond(cfg.Lang, message, func() Snapshot { return b.read(ctx) })
	}
	if err := b.send(ctx, out); err != nil && ctx.Err() == nil {
		slog.Warn("telegram: answer not sent", "error", err)
	}
}

func respond(lang, message string, read func() Snapshot) string {
	command, _, _ := strings.Cut(strings.TrimSpace(message), " ")
	switch {
	case command == "/status" || message == text(lang, "cmd_status"):
		return read().status(lang)
	case command == "/docker" || message == text(lang, "cmd_docker"):
		return read().containers(lang)
	case command == "/services" || message == text(lang, "cmd_services"):
		return read().services(lang)
	}
	return text(lang, "help")
}

// send writes to the owner and shows the buttons.
func (b *Bot) send(ctx context.Context, message string) error {
	cfg := b.current()
	if cfg.Chat == 0 {
		return nil
	}
	if r := []rune(message); len(r) > 4000 { // Telegram allows 4096
		message = string(r[:4000]) + "…"
	}
	return b.call(ctx, cfg.Token, "sendMessage", map[string]any{
		"chat_id": cfg.Chat, "text": message,
		"reply_markup": map[string]any{
			"is_persistent": true, "resize_keyboard": true,
			"keyboard": [][]map[string]string{
				{{"text": text(cfg.Lang, "cmd_status")}},
				{{"text": text(cfg.Lang, "cmd_docker")}, {"text": text(cfg.Lang, "cmd_services")}},
			},
		},
	}, nil)
}

func (b *Bot) monitor(ctx context.Context) {
	watch := newWatcher()
	first := true
	for ctx.Err() == nil {
		if cfg := b.current(); cfg.Chat == 0 {
			watch, first, b.pending = newWatcher(), false, nil
		} else {
			snap := b.read(ctx)
			if ctx.Err() != nil {
				return
			}
			if first && snap.Info.UptimeSeconds < bootWindow {
				b.pending = append(b.pending, text(cfg.Lang, "booted")+"\n\n"+snap.status(cfg.Lang))
			}
			first = false
			b.pending = append(b.pending, watch.check(snap, cfg.Lang)...)
			b.flush(ctx)
		}
		sleep(ctx, checkInterval)
	}
}

// flush keeps the warnings that could not be sent for the next round.
func (b *Bot) flush(ctx context.Context) {
	if extra := len(b.pending) - maxPending; extra > 0 {
		b.pending = b.pending[extra:]
	}
	for len(b.pending) > 0 {
		err := b.send(ctx, b.pending[0])
		if err != nil && !isCode(err, 400) && !isCode(err, 403) { // those never succeed later
			return
		}
		if err != nil {
			slog.Warn("telegram: warning dropped", "error", err)
		}
		b.pending = b.pending[1:]
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
