// Package bot is a Telegram bot that reports the state of the Pi to its owner
// and warns about problems. It can restart containers, failed services and the Pi
// and install updates; everything that interrupts something is confirmed first.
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
	"strings"
	"sync"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/network"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
	"github.com/Mirkomol/RasPiMen/internal/updates"
)

const (
	checkInterval = 30 * time.Second
	maxPending    = 50
	bootWindow    = 10 * 60 // seconds of uptime in which a start counts as a boot
)

type config struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	Lang     string `json:"lang"`
	Code     string `json:"code,omitempty"`     // pairs the first chat, then it is cleared
	Chat     int64  `json:"chat,omitempty"`     // the only chat that gets answers
	Report   string `json:"report,omitempty"`   // time of the daily report or "off"
	Reported string `json:"reported,omitempty"` // date of the last one
	Muted    int64  `json:"muted,omitempty"`    // no warnings before this moment

	Emails map[string]string `json:"emails,omitempty"` // Claude login -> address it used

	Rebooted string `json:"rebooted,omitempty"` // the last confirmation that was used
}

// Status is what the interface shows. The token never leaves the Pi.
type Status struct {
	Connected bool   `json:"connected"`
	Paired    bool   `json:"paired"`
	Username  string `json:"username"`
	Link      string `json:"link,omitempty"`  // opens the bot and pairs it
	Report    string `json:"report"`          // time of the daily report or "off"
	Error     string `json:"error,omitempty"` // conflict, bad_token or offline
}

// Host is what the bot can see and do on the Pi.
type Host struct {
	Read      func(context.Context) Snapshot
	History   func(span string) []sysinfo.Sample
	Processes func() []sysinfo.Process
	Network   func(context.Context) (network.Status, error)
	Updates   func(context.Context) (updates.Status, error)
	Logs      func(ctx context.Context, container string, lines int) ([]string, error)
	Usage     func(ctx context.Context, container string) (cpu float64, memory uint64)

	Container func(ctx context.Context, id, action string) error
	Service   func(ctx context.Context, unit, action string) error
	Upgrade   func(done func(error)) error // fails if another operation runs
	Reboot    func() error

	Claude Claude // nil if there is nothing to look after
}

type Bot struct {
	api  telegram.Client
	path string
	host Host

	mu      sync.Mutex
	cfg     config
	fault   string
	signing *signIn            // a Claude sign-in that waits for its code
	wake    chan struct{}      // the configuration changed
	cancel  context.CancelFunc // stops the running poll

	pending []reply    // warnings that wait for the network; used only by monitor
	late    chan reply // results of long operations
}

// Open loads the saved bot.
func Open(dir string, host Host) (*Bot, error) {
	b := &Bot{path: filepath.Join(dir, "telegram.json"), host: host, wake: make(chan struct{}, 1), late: make(chan reply, 4)}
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
	s := Status{Connected: b.cfg.Token != "", Paired: b.cfg.Chat != 0, Username: b.cfg.Username, Report: reportTime(b.cfg), Error: b.fault}
	if b.cfg.Code != "" {
		s.Link = "https://t.me/" + b.cfg.Username + "?start=" + b.cfg.Code
	}
	return s
}

// Connect checks the token with Telegram and waits for the owner to press Start.
func (b *Bot) Connect(ctx context.Context, token, lang string) error {
	token = strings.TrimSpace(token)
	name, err := b.api.Check(ctx, token)
	if err != nil {
		return err
	}
	if lang != "en" {
		lang = "uz"
	}
	return b.replace(config{Token: token, Username: name, Lang: lang, Code: rand.Text()})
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

func (b *Bot) change(edit func(*config)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.cfg
	edit(&c)
	if err := b.save(c); err != nil {
		slog.Error("telegram: cannot save the settings", "error", err)
	}
}

// say hands a message to monitor, which repeats it until it is delivered.
func (b *Bot) say(r reply) {
	select {
	case b.late <- r:
	default:
	}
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
			b.menu(poll, cfg)
			b.poll(poll, cfg.Token)
		}
		select {
		case <-ctx.Done():
		case <-b.wake:
		}
		cancel()
	}
}

// Has reports whether this is the token of the connected bot.
func (b *Bot) Has(token string) bool {
	own := b.current().Token
	return own != "" && telegram.BotID(own) == telegram.BotID(strings.TrimSpace(token))
}

func (b *Bot) poll(ctx context.Context, token string) {
	b.api.Poll(ctx, token, b.report, func(u telegram.Update) {
		if m := u.Message; m != nil && m.Chat.Type == "private" {
			b.answer(ctx, token, m.Chat.ID, m.ID, m.Text)
		}
		// In a private chat the chat and the person have the same number.
		if p := u.Press; p != nil && p.Message != nil && p.From.ID == p.Message.Chat.ID {
			b.pressed(ctx, token, p.ID, p.Message.Chat.ID, p.Message.ID, p.Data)
		}
	})
}

// report keeps the reason for the interface and logs it once.
func (b *Bot) report(err error) {
	fault := telegram.Fault(err)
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

// menu fills the list of commands in Telegram.
func (b *Bot) menu(ctx context.Context, cfg config) {
	list := []map[string]string{}
	for _, c := range commands {
		list = append(list, map[string]string{"command": c.command, "description": text(cfg.Lang, c.key)})
	}
	_ = b.api.Call(ctx, cfg.Token, "setMyCommands", map[string]any{"commands": list}, nil)
}

// owner returns the configuration if the chat may control this bot.
func (b *Bot) owner(token string, chat int64) (config, bool) {
	cfg := b.current()
	return cfg, cfg.Chat != 0 && cfg.Chat == chat && cfg.Token == token
}

// answer ignores everybody except the owner.
func (b *Bot) answer(ctx context.Context, token string, chat, id int64, message string) {
	paired := b.pair(token, chat, message)
	cfg, ok := b.owner(token, chat)
	if !ok {
		return
	}
	if b.takeCode(ctx, cfg, chat, id, message) {
		return
	}
	page := pageOf(cfg.Lang, message)
	switch {
	case paired:
		b.log(ctx, b.send(ctx, reply{Text: text(cfg.Lang, "hello")}))
	case page == "":
		b.log(ctx, b.send(ctx, reply{Text: text(cfg.Lang, "help")}))
	case strings.HasPrefix(page, "chart:"):
		b.picture(ctx, cfg, chat, 0, page)
	default:
		b.log(ctx, b.api.Send(ctx, token, chat, b.press(ctx, cfg.Lang, page)))
	}
}

// pageOf finds the page for a command or for a key, in any language.
func pageOf(lang, message string) string {
	message = strings.TrimSpace(message)
	word, _, _ := strings.Cut(message, " ")
	word, _, _ = strings.Cut(word, "@")
	for _, c := range commands {
		if word == "/"+c.command || message == texts[c.key][0] || message == texts[c.key][1] {
			return c.page
		}
	}
	return ""
}

func (b *Bot) log(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		slog.Warn("telegram: answer not sent", "error", err)
	}
}

// slow actions get a note, because they take a few seconds.
var slow = map[string]bool{"restart": true, "stop": true, "start": true, "svcdo": true, "chart": true, "updates": true, "claude": true, "cllogin": true}

// pressed answers a button by changing the message it belongs to.
func (b *Bot) pressed(ctx context.Context, token, press string, chat, message int64, data string) {
	cfg, ok := b.owner(token, chat)
	if !ok {
		return
	}
	// First stop the spinner on the button.
	action, _, _ := strings.Cut(data, ":")
	note := map[string]any{"callback_query_id": press}
	if slow[action] {
		note["text"] = text(cfg.Lang, "working")
	}
	_ = b.api.Call(ctx, token, "answerCallbackQuery", note, nil)
	switch action {
	case "chart": // a text cannot become a picture, so this is a new message
		b.picture(ctx, cfg, chat, 0, data)
	case "redraw":
		b.picture(ctx, cfg, chat, message, data)
	case "close":
		_ = b.api.Call(ctx, token, "deleteMessage", map[string]any{"chat_id": chat, "message_id": message}, nil)
	default:
		b.log(ctx, b.api.Edit(ctx, token, chat, message, b.press(ctx, cfg.Lang, data)))
	}
}

// picture sends the chart for an hour or a day.
func (b *Bot) picture(ctx context.Context, cfg config, chat, message int64, data string) {
	_, span, _ := strings.Cut(data, ":")
	samples, title := b.host.History("day"), "chart_day"
	if span != "day" {
		span, title = "hour", "chart_hour"
		if samples = samples[max(0, len(samples)-60):]; len(samples) < 10 {
			samples = b.host.History("live") // the panel has just started
		}
	}
	png, err := chart(cfg.Lang, samples)
	if err != nil || png == nil {
		b.log(ctx, err)
		b.log(ctx, b.send(ctx, reply{Text: text(cfg.Lang, "chart_empty")}))
		return
	}
	err = b.api.Photo(ctx, cfg.Token, chat, message, png, reply{Text: text(cfg.Lang, title), Buttons: [][]button{
		{btn(cfg.Lang, "btn_hour", "redraw:hour"), btn(cfg.Lang, "btn_day", "redraw:day")},
		{btn(cfg.Lang, "btn_refresh", "redraw:"+span), btn(cfg.Lang, "btn_close", "close")},
	}})
	if telegram.IsCode(err, 400) && strings.Contains(err.Error(), "not modified") {
		return
	}
	b.log(ctx, err)
}

// send writes to the owner. Messages without buttons of their own bring the
// menu below the text field.
func (b *Bot) send(ctx context.Context, m reply) error {
	cfg := b.current()
	if cfg.Chat == 0 {
		return nil
	}
	if m.Buttons == nil {
		m.Keyboard = keyboard(cfg.Lang)
	}
	return b.api.Send(ctx, cfg.Token, cfg.Chat, m)
}

func (b *Bot) monitor(ctx context.Context) {
	watch := newWatcher()
	first := true
	logins := map[string]level{}
	var looked time.Time
	for ctx.Err() == nil {
		if cfg := b.current(); cfg.Chat == 0 {
			watch, first, b.pending = newWatcher(), false, nil
			logins, looked = map[string]level{}, time.Time{}
		} else {
			snap := b.host.Read(ctx)
			if ctx.Err() != nil {
				return
			}
			if first && snap.Info.UptimeSeconds < bootWindow {
				b.pending = append(b.pending, reply{Title: text(cfg.Lang, "booted"), Text: snap.status(cfg.Lang)})
			}
			first = false
			if warnings := watch.check(snap, cfg.Lang); time.Now().Unix() >= cfg.Muted {
				b.pending = append(b.pending, warnings...)
			}
			// While warnings are off the logins are not looked at, so none is lost.
			if b.host.Claude != nil && time.Now().Unix() >= cfg.Muted && time.Since(looked) >= claudeInterval {
				looked = time.Now()
				list := b.host.Claude.Accounts(ctx)
				b.remember(list)
				b.pending = append(b.pending, claudeWarnings(logins, list, cfg.Lang, looked)...)
			}
			if b.takeReport(time.Now()) {
				b.pending = append(b.pending, reply{Title: text(cfg.Lang, "report"), Text: snap.report(cfg.Lang)})
			}
			b.flush(ctx)
		}
		select {
		case <-ctx.Done():
		case m := <-b.late:
			b.pending = append(b.pending, m)
			b.flush(ctx)
			telegram.Sleep(ctx, checkInterval)
		case <-time.After(checkInterval):
		}
	}
}

// flush keeps the warnings that could not be sent for the next round.
func (b *Bot) flush(ctx context.Context) {
	if extra := len(b.pending) - maxPending; extra > 0 {
		b.pending = b.pending[extra:]
	}
	for len(b.pending) > 0 {
		err := b.send(ctx, b.pending[0])
		if err != nil && !telegram.IsCode(err, 400) && !telegram.IsCode(err, 403) { // those never succeed later
			return
		}
		if err != nil {
			slog.Warn("telegram: warning dropped", "error", err)
		}
		b.pending = b.pending[1:]
	}
}
