package keepers

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

type (
	button = telegram.Button
	reply  = telegram.Reply
)

// settle is how long a program gets to start before its state is shown.
const settle = 3 * time.Second

func btn(lang, key, data string) button { return button{Text: text(lang, key), Data: data} }

func nameOf(u telegram.User) string {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name == "" {
		name = u.Username
	}
	if name == "" {
		name = strconv.FormatInt(u.ID, 10)
	}
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	return name
}

func (k *keeper) handle(ctx context.Context, u telegram.Update) {
	switch {
	case u.Message != nil && u.Message.Chat.Type == "private":
		k.message(ctx, *u.Message)
	// In a private chat the chat and the person have the same number.
	case u.Press != nil && u.Press.Message != nil && u.Press.From.ID == u.Press.Message.Chat.ID:
		k.press(ctx, *u.Press)
	}
}

func (k *keeper) log(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		slog.Warn("keeper: answer not sent", "error", err)
	}
}

// message tells strangers only how to get in. Any text of a known person brings the main page.
func (k *keeper) message(ctx context.Context, msg telegram.Message) {
	chat := msg.Chat.ID
	if code, ok := strings.CutPrefix(msg.Text, "/start "); ok {
		who := person{chat, nameOf(msg.From)}
		if k.m.join(k.id, who, strings.TrimSpace(code)) {
			cfg := k.m.get(k.id)
			_ = k.m.api.Call(ctx, k.token, "setMyCommands", map[string]any{"commands": []map[string]string{{"command": "start", "description": text(cfg.Lang, "cmd_start")}}}, nil)
			k.log(ctx, k.m.api.Send(ctx, k.token, chat, reply{Title: "👋 " + cfg.Container, Text: text(cfg.Lang, "hello"), Keyboard: [][]string{{text(cfg.Lang, "btn_home")}}}))
			if !cfg.first(chat) {
				k.others(ctx, cfg, chat, reply{Text: fmt.Sprintf(text(cfg.Lang, "joined"), who.Name)})
			}
		}
	}
	switch cfg := k.m.get(k.id); {
	case cfg.knows(chat):
		k.log(ctx, k.m.api.Send(ctx, k.token, chat, k.home(ctx, cfg, chat, "")))
	case strings.HasPrefix(msg.Text, "/start"):
		key := "stranger"
		if len(cfg.People) == 0 {
			key = "not_paired"
		}
		slog.Info("keeper: start without a valid link", "bot", cfg.Username)
		k.log(ctx, k.m.api.Send(ctx, k.token, chat, reply{Text: text(cfg.Lang, key)}))
	}
}

// others tells everybody except one person at once.
func (k *keeper) others(ctx context.Context, cfg config, except int64, r reply) {
	for _, p := range cfg.People {
		if p.ID != except {
			k.log(ctx, k.m.api.Send(ctx, k.token, p.ID, r))
		}
	}
}

func (k *keeper) press(ctx context.Context, p telegram.Press) {
	chat := p.Message.Chat.ID
	cfg := k.m.get(k.id)
	if !cfg.knows(chat) {
		return
	}
	note := map[string]any{"callback_query_id": p.ID}
	if p.Data == "restart" || p.Data == "start" {
		note["text"] = text(cfg.Lang, "working")
	}
	_ = k.m.api.Call(ctx, k.token, "answerCallbackQuery", note, nil)
	show := func(r reply) { k.log(ctx, k.m.api.Edit(ctx, k.token, chat, p.Message.ID, r)) }
	action, value, _ := strings.Cut(p.Data, ":")
	switch action {
	case "ask":
		show(k.question(cfg, "sure_restart", "restart"))
	case "restart", "start":
		show(reply{Title: text(cfg.Lang, "wait"), Text: text(cfg.Lang, "wait_text")})
		show(k.do(ctx, cfg, chat, action))
	case "errors":
		show(k.errors(ctx, cfg))
	case "people", "invite", "remove":
		show(k.people(cfg, chat, action, value))
	default:
		show(k.home(ctx, cfg, chat, ""))
	}
}

func (k *keeper) question(cfg config, key, yes string) reply {
	return reply{Title: "🤖 " + cfg.Container, Text: text(cfg.Lang, key), Buttons: [][]button{{btn(cfg.Lang, "btn_yes", yes), btn(cfg.Lang, "btn_no", "home")}}}
}

func (k *keeper) do(ctx context.Context, cfg config, chat int64, action string) reply {
	long, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	c, err := find(long, k.m.host, cfg.Container)
	if err == nil && c == nil {
		err = ErrContainer
	}
	if err == nil {
		err = k.m.host.Do(long, c.ID, action)
	}
	slog.Info("change", "source", "keeper", "action", action, "container", cfg.Container, "error", err)
	if err != nil {
		return reply{Title: text(cfg.Lang, "failed_action"), Text: err.Error(), Buttons: [][]button{{btn(cfg.Lang, "btn_home", "home")}}}
	}
	for _, p := range cfg.People {
		if p.ID == chat {
			k.others(ctx, cfg, chat, reply{Text: fmt.Sprintf(text(cfg.Lang, "someone_"+action), p.Name)})
		}
	}
	telegram.Sleep(ctx, min(settle, k.m.every))
	return k.home(ctx, k.m.get(k.id), chat, text(cfg.Lang, "done_"+action))
}

func mainButtons(cfg config, c *docker.Container, chat int64) [][]button {
	l := cfg.Lang
	out := [][]button{}
	switch {
	case c == nil:
	case c.State == "running" || c.State == "restarting":
		out = append(out, []button{btn(l, "btn_restart", "ask")}, []button{btn(l, "btn_errors", "errors")})
	default:
		out = append(out, []button{btn(l, "btn_start", "start")}, []button{btn(l, "btn_errors", "errors")})
	}
	if cfg.first(chat) {
		out = append(out, []button{btn(l, "btn_people", "people")})
	}
	return out
}

// home is the main page. Its first line says whether the program works.
func (k *keeper) home(ctx context.Context, cfg config, chat int64, note string) reply {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	l := cfg.Lang
	c, err := find(ctx, k.m.host, cfg.Container)
	r := reply{Title: "🤖 " + cfg.Container, Buttons: mainButtons(cfg, c, chat)}
	var out []string
	if note != "" {
		out = append(out, note, "")
	}
	if err != nil || c == nil {
		key := "no_docker"
		if err == nil {
			key = "warn_gone_text"
		}
		r.Text = strings.Join(append(out, "🔴 "+text(l, key)), "\n")
		return r
	}
	now := time.Now()
	lines, _ := k.m.host.Since(ctx, c.ID, now.Add(-24*time.Hour), dayLines)
	h := read(lines)
	started, startErr := k.m.host.Started(ctx, c.ID)
	failing := c.Healthy() && h.failing(now, started)
	switch {
	case !c.Healthy():
		out = append(out, text(l, "state_down"))
	case failing:
		out = append(out, text(l, "state_failing"))
	default:
		out = append(out, text(l, "state_good"))
	}
	if startErr == nil && c.State == "running" {
		out = append(out, fmt.Sprintf(text(l, "since"), telegram.Span(l, now.Sub(started))))
	}
	if failing {
		why := explain(h.errors[len(h.errors)-1].Text)
		out = append(out, "", "💡 "+text(l, why))
	}
	out = append(out, "", fmt.Sprintf(text(l, "errors"), len(h.errors)))
	if h.lines > 0 {
		out = append(out, fmt.Sprintf(text(l, "last_line"), telegram.Span(l, now.Sub(h.last))))
	}
	r.Text = strings.Join(out, "\n")
	return r
}

func (k *keeper) errors(ctx context.Context, cfg config) reply {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	l := cfg.Lang
	r := reply{Title: text(l, "btn_errors"), Buttons: [][]button{{btn(l, "btn_home", "home")}}}
	c, err := find(ctx, k.m.host, cfg.Container)
	if err != nil || c == nil {
		r.Text = "🔴 " + text(l, "warn_gone_text")
		return r
	}
	lines, err := k.m.host.Since(ctx, c.ID, time.Now().Add(-24*time.Hour), dayLines)
	if err != nil {
		r.Text = "🔴 " + err.Error()
		return r
	}
	list := read(lines).errors
	r.Title = fmt.Sprintf(text(l, "errors_title"), len(list))
	if len(list) == 0 {
		r.Text = text(l, "no_errors")
		return r
	}
	r.Text = "💡 " + text(l, explain(list[len(list)-1].Text))
	out := []string{}
	for _, x := range list[max(0, len(list)-25):] {
		t := []rune(stampPattern.ReplaceAllString(telegram.CleanLog(x.Text), ""))
		if len(t) > 160 {
			t = append(t[:160], '…')
		}
		out = append(out, x.Time.Local().Format("02.01 15:04")+"  "+string(t))
	}
	r.Log = strings.Join(out, "\n")
	return r
}

func (k *keeper) people(cfg config, chat int64, action, value string) reply {
	l := cfg.Lang
	r := reply{Title: text(l, "btn_people"), Buttons: [][]button{{btn(l, "btn_home", "home")}}}
	if !cfg.first(chat) {
		r.Text = text(l, "only_first")
		return r
	}
	switch action {
	case "invite":
		if len(cfg.People) >= maxPeople {
			r.Text = text(l, "full")
			return r
		}
		k.m.edit(k.id, func(c *config) bool { c.Code, c.Until = rand.Text(), time.Now().Add(inviteTime); return true })
		address := link(k.m.get(k.id))
		share := "https://t.me/share/url?url=" + url.QueryEscape(address) + "&text=" + url.QueryEscape(fmt.Sprintf(text(l, "invite_text"), cfg.Container))
		r.Text = text(l, "invite") + "\n\n" + address
		r.Buttons = [][]button{{{Text: text(l, "btn_share"), URL: share}}, {btn(l, "btn_back", "people")}}
		return r
	case "remove":
		id, _ := strconv.ParseInt(value, 10, 64)
		k.m.edit(k.id, func(c *config) bool {
			for i, p := range c.People {
				if i > 0 && p.ID == id {
					c.People = append(c.People[:i], c.People[i+1:]...)
					return true
				}
			}
			return false
		})
		cfg = k.m.get(k.id)
	}
	names, rows := []string{}, [][]button{}
	for i, p := range cfg.People {
		names = append(names, "• "+p.Name)
		if i > 0 {
			rows = append(rows, []button{{Text: "✖️ " + p.Name, Data: "remove:" + strconv.FormatInt(p.ID, 10)}})
		}
	}
	r.Text = text(l, "people") + "\n" + strings.Join(names, "\n")
	r.Buttons = append(append(rows, []button{btn(l, "btn_invite", "invite")}), r.Buttons...)
	return r
}
