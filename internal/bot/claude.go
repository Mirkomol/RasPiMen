package bot

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/claude"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const (
	claudeInterval = 10 * time.Minute // each check starts claude, which is heavy for a Pi
	claudeSoon     = 48 * time.Hour
	loginTime      = 10 * time.Minute
)

// The page of claude.ai gives the code as two parts with # between them.
var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,200}#[A-Za-z0-9_-]{8,200}$`)

// Claude is what the bot can do with the Claude Code logins.
type Claude interface {
	Accounts(context.Context) []claude.Account
	Login(ctx context.Context, id string) (claude.Session, error)
}

type signIn struct {
	id      string
	session claude.Session
	until   time.Time
}

type level int

const (
	works level = iota
	ending
	signedOut
)

func levelOf(a claude.Account, now time.Time) level {
	switch {
	case !a.LoggedIn || !a.Expires.IsZero() && !now.Before(a.Expires):
		return signedOut
	case !a.Expires.IsZero() && a.Expires.Sub(now) < claudeSoon:
		return ending
	}
	return works
}

// place names where a login lives.
func place(lang, id string) string {
	kind, name, _ := strings.Cut(id, ":")
	if kind == "container" {
		return fmt.Sprintf(text(lang, "claude_container"), name)
	}
	return fmt.Sprintf(text(lang, "claude_user"), name)
}

func state(lang string, a claude.Account, now time.Time) string {
	if a.Err != nil {
		return "⚪️ " + place(lang, a.ID) + "\n" + text(lang, "claude_unknown")
	}
	out := []string{}
	switch levelOf(a, now) {
	case signedOut:
		out = append(out, "🔴 "+place(lang, a.ID), text(lang, "claude_out"))
	case ending:
		out = append(out, "🟡 "+place(lang, a.ID), fmt.Sprintf(text(lang, "claude_ends"), telegram.Span(lang, a.Expires.Sub(now))))
	default:
		out = append(out, "🟢 "+place(lang, a.ID), text(lang, "claude_in"))
	}
	if a.Email != "" {
		out = append(out, "👤 "+a.Email)
	}
	if !a.Expires.IsZero() && now.Before(a.Expires) {
		out = append(out, fmt.Sprintf(text(lang, "claude_until"), a.Expires.Local().Format("02.01.2006 15:04")))
	}
	return strings.Join(out, "\n")
}

func loginButton(lang, id string) []button {
	_, name, _ := strings.Cut(id, ":")
	return []button{{Text: text(lang, "btn_login") + " · " + name, Data: "cllogin:" + id}}
}

// remember keeps the address of each login, to notice if another account is used.
func (b *Bot) remember(list []claude.Account) {
	for _, a := range list {
		if a.LoggedIn && a.Email != "" && b.current().Emails[a.ID] == "" {
			b.keepEmail(a.ID, a.Email)
		}
	}
}

func (b *Bot) keepEmail(id, email string) {
	b.change(func(c *config) {
		emails := map[string]string{id: email}
		for k, v := range c.Emails {
			if k != id {
				emails[k] = v
			}
		}
		c.Emails = emails
	})
}

func (b *Bot) claudePage(ctx context.Context, lang string) reply {
	page := reply{Title: "🤖 Claude"}
	var list []claude.Account
	if b.host.Claude != nil {
		list = b.host.Claude.Accounts(ctx)
	}
	b.remember(list)
	parts := []string{}
	for _, a := range list {
		parts = append(parts, state(lang, a, time.Now()))
		if len("cllogin:"+a.ID) <= 64 { // what a button can carry
			page.Buttons = append(page.Buttons, loginButton(lang, a.ID))
		}
	}
	if page.Text = strings.Join(parts, "\n\n"); page.Text == "" {
		page.Text = text(lang, "claude_none")
	}
	page.Buttons = append(page.Buttons, footer(lang, "claude"))
	return page
}

// claudeWarnings tells once when a login gets worse and once when it works again.
func claudeWarnings(known map[string]level, list []claude.Account, lang string, now time.Time) []reply {
	var out []reply
	for _, a := range list {
		if a.Err != nil {
			continue
		}
		was, is := known[a.ID], levelOf(a, now)
		known[a.ID] = is
		switch {
		case is > was:
			out = append(out, reply{Title: "🤖 Claude", Text: state(lang, a, now), Buttons: [][]button{loginButton(lang, a.ID)}})
		case is == works && was != works:
			out = append(out, reply{Title: "🤖 Claude", Text: state(lang, a, now)})
		}
	}
	return out
}

func (b *Bot) takeSignIn() *signIn {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.signing
	b.signing = nil
	return s
}

func (b *Bot) stopSignIn() {
	if s := b.takeSignIn(); s != nil {
		s.session.Close()
	}
}

func (b *Bot) startSignIn(ctx context.Context, lang, id string) reply {
	b.stopSignIn()
	back := []button{btn(lang, "btn_back_claude", "claude")}
	page := reply{Title: "🔑 " + place(lang, id), Buttons: [][]button{back}}
	if b.host.Claude == nil {
		page.Text = text(lang, "claude_none")
		return page
	}
	session, err := b.host.Claude.Login(ctx, id)
	slog.Info("change", "source", "telegram", "action", "claude login", "login", id, "error", err)
	if err != nil {
		page.Text = text(lang, "failed_action") + "\n" + err.Error()
		return page
	}
	b.mu.Lock()
	b.signing = &signIn{id: id, session: session, until: time.Now().Add(loginTime)}
	b.mu.Unlock()
	page.Text = text(lang, "claude_steps")
	if email := b.current().Emails[id]; email != "" {
		page.Text += "\n\n" + fmt.Sprintf(text(lang, "claude_use"), email)
	}
	page.Buttons = [][]button{{{Text: text(lang, "btn_open_claude"), URL: session.URL()}}, {btn(lang, "btn_cancel", "clcancel")}}
	return page
}

// takeCode finishes the sign-in if the message is the code it waits for.
func (b *Bot) takeCode(ctx context.Context, cfg config, chat, message int64, code string) bool {
	code = strings.TrimSpace(code)
	if !codePattern.MatchString(code) {
		return false
	}
	// The code should not stay in the chat.
	_ = b.api.Call(ctx, cfg.Token, "deleteMessage", map[string]any{"chat_id": chat, "message_id": message}, nil)
	lang := cfg.Lang
	s := b.takeSignIn()
	if s == nil || time.Now().After(s.until) {
		if s != nil {
			s.session.Close()
		}
		b.log(ctx, b.send(ctx, reply{Text: text(lang, "claude_late")}))
		return true
	}
	err := s.session.Finish(code)
	slog.Info("change", "source", "telegram", "action", "claude code", "login", s.id, "error", err)
	out := reply{Title: "🤖 Claude", Buttons: [][]button{{btn(lang, "btn_back_claude", "claude")}}}
	if err != nil {
		out.Text = "🔴 " + text(lang, "claude_failed")
		out.Buttons = append([][]button{loginButton(lang, s.id)}, out.Buttons...)
		b.log(ctx, b.send(ctx, out))
		return true
	}
	for _, a := range b.host.Claude.Accounts(ctx) {
		if a.ID != s.id {
			continue
		}
		out.Text = state(lang, a, time.Now())
		if before := cfg.Emails[s.id]; before != "" && a.Email != "" && a.Email != before {
			out.Text += "\n\n" + fmt.Sprintf(text(lang, "claude_other"), before)
			out.Buttons = append([][]button{loginButton(lang, s.id)}, out.Buttons...)
		} else if a.Email != "" {
			b.keepEmail(a.ID, a.Email)
		}
	}
	if out.Text == "" {
		out.Text = text(lang, "claude_done")
	}
	b.log(ctx, b.send(ctx, out))
	return true
}
