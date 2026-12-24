package chatbots

import (
	"crypto/subtle"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const perMinute = 20 // messages of one visitor; more are ignored

// Every text as {Uzbek, English}. In Uzbek the letter o' is always written as ö.
var texts = map[string][2]string{
	"owner": {
		"✅ Endi bu bot egasi sizsiz. Mijozlar yozgan xabarlar shu yerga keladi.\n\nJavob berish uchun mijoz xabarini bosib turib «Javob berish»ni (Reply) tanlang va yozing.",
		"✅ You are now the owner of this bot. Messages from visitors will arrive here.\n\nTo answer, reply to the message of a visitor.",
	},
	"received":   {"✅ Xabaringiz qabul qilindi. Tez orada javob beramiz.", "✅ We have received your message and will answer soon."},
	"choose":     {"Kerakli bölimni tanlang.", "Please choose a topic."},
	"how":        {"Javob berish uchun mijoz ismi yozilgan xabarga «Javob berish» (Reply) qiling.", "To answer, reply to the message that shows the name of the visitor."},
	"sent":       {"✅ Yuborildi", "✅ Sent"},
	"not_sent":   {"🔴 Yuborilmadi. Mijoz botni bloklagan bölishi mumkin.", "🔴 Not sent. The visitor may have blocked the bot."},
	"attachment": {"(ilova quyida)", "(attachment below)"},
	"start":      {"Boshlash", "Start"},
}

var (
	command = regexp.MustCompile(`^/[a-z0-9_]{1,32}$`)
	// The end of the first line of a visitor's message, written by header.
	visitor = regexp.MustCompile(` · id([0-9]{1,20})$`)
)

// talk is the conversation logic of one bot. It is used by one goroutine.
type talk struct {
	config
	call func(method string, params, into any) error
	pair func(owner int64) error

	window time.Time
	count  map[int64]int       // messages of a visitor in this minute
	acked  map[int64]time.Time // when a visitor was last told that the message arrived
}

func (t *talk) text(key string) string {
	if t.Lang == "en" {
		return texts[key][1]
	}
	return texts[key][0]
}

func (t *talk) send(chat int64, message string, extra map[string]any) error {
	params := map[string]any{"chat_id": chat, "text": telegram.Limit(message)}
	for k, v := range extra {
		params[k] = v
	}
	err := t.call("sendMessage", params, nil)
	if err != nil && !telegram.IsCode(err, 403) { // 403: blocked by the visitor
		slog.Warn("chatbot: not sent", "bot", t.Username, "error", err)
	}
	return err
}

func (t *talk) buttons() map[string]any {
	if len(t.Answers) == 0 {
		return map[string]any{"reply_markup": map[string]any{"remove_keyboard": true}}
	}
	var rows [][]map[string]string
	for i, a := range t.Answers {
		b := map[string]string{"text": a.Trigger}
		if i%2 == 0 {
			rows = append(rows, []map[string]string{b})
		} else {
			rows[len(rows)-1] = append(rows[len(rows)-1], b)
		}
	}
	return map[string]any{"reply_markup": map[string]any{"keyboard": rows, "resize_keyboard": true}}
}

// setMenu fills the command menu with the answers that are commands.
func (t *talk) setMenu() {
	list := []map[string]string{{"command": "start", "description": t.text("start")}}
	for _, a := range t.Answers {
		if name := strings.ToLower(a.Trigger); command.MatchString(name) && name != "/start" {
			first, _, _ := strings.Cut(a.Text, "\n")
			if r := []rune(first); len(r) > 60 {
				first = string(r[:60]) + "…"
			}
			list = append(list, map[string]string{"command": name[1:], "description": first})
		}
	}
	_ = t.call("setMyCommands", map[string]any{"commands": list}, nil)
}

// find prefers the exact button, then a word inside the message.
func find(answers []Answer, message string) (string, bool) {
	message = strings.ToLower(strings.Join(strings.Fields(message), " "))
	if message == "" {
		return "", false
	}
	if strings.HasPrefix(message, "/") {
		message, _, _ = strings.Cut(message, " ")
		message, _, _ = strings.Cut(message, "@") // /price@my_bot
	}
	for _, a := range answers {
		if strings.ToLower(a.Trigger) == message {
			return a.Text, true
		}
	}
	best := Answer{}
	for _, a := range answers {
		if n := utf8.RuneCountInString(a.Trigger); n >= 3 && n > utf8.RuneCountInString(best.Trigger) && strings.Contains(message, strings.ToLower(a.Trigger)) {
			best = a
		}
	}
	return best.Text, best.Trigger != ""
}

func (t *talk) allowed(chat int64, now time.Time) bool {
	if t.count == nil || now.Sub(t.window) > time.Minute {
		t.window, t.count = now, map[int64]int{}
	}
	t.count[chat]++
	return t.count[chat] <= perMinute
}

func (t *talk) handle(m telegram.Message) {
	chat := m.Chat.ID
	if code, ok := strings.CutPrefix(m.Text, "/start "); ok && t.Code != "" && subtle.ConstantTimeCompare([]byte(strings.TrimSpace(code)), []byte(t.Code)) == 1 {
		if err := t.pair(chat); err != nil {
			slog.Error("chatbot: cannot save the owner", "bot", t.Username, "error", err)
			return
		}
		t.Owner, t.Code = chat, ""
		_ = t.send(chat, t.text("owner"), t.buttons())
		return
	}
	if chat == t.Owner && m.ReplyTo != nil {
		t.reply(m)
		return
	}
	if chat != t.Owner && !t.allowed(chat, time.Now()) {
		return
	}
	first, _, _ := strings.Cut(m.Text, " ")
	if first == "/start" || first == "/help" {
		_ = t.send(chat, t.Welcome, t.buttons())
		return
	}
	if answer, ok := find(t.Answers, m.Text); ok {
		_ = t.send(chat, answer, t.buttons())
		return
	}
	switch {
	case !t.Mailbox || t.Owner == 0:
		if len(t.Answers) > 0 {
			_ = t.send(chat, t.text("choose"), t.buttons())
		} else {
			_ = t.send(chat, t.Welcome, nil)
		}
	case chat == t.Owner:
		_ = t.send(chat, t.text("how"), nil)
	default:
		t.deliver(m)
	}
}

// header names the visitor. Its last part is how reply finds the chat again, so
// nothing has to be stored about visitors.
func header(u telegram.User) string {
	name := strings.Join(strings.Fields(u.FirstName+" "+u.LastName), " ")
	if u.Username != "" {
		name = strings.TrimSpace(name + " @" + u.Username)
	}
	return fmt.Sprintf("👤 %s · id%d", name, u.ID)
}

func visitorOf(m *telegram.Message) (int64, bool) {
	first, _, _ := strings.Cut(m.Text, "\n")
	found := visitor.FindStringSubmatch(first)
	if !m.From.IsBot || found == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(found[1], 10, 64)
	return id, err == nil
}

// deliver passes a visitor's message to the owner.
func (t *talk) deliver(m telegram.Message) {
	head := header(m.From)
	if m.Text != "" {
		if t.send(t.Owner, head+"\n"+m.Text, nil) != nil {
			return
		}
	} else {
		if t.send(t.Owner, head+"\n"+t.text("attachment"), nil) != nil {
			return
		}
		if err := t.call("copyMessage", map[string]any{"chat_id": t.Owner, "from_chat_id": m.Chat.ID, "message_id": m.ID}, nil); err != nil {
			slog.Warn("chatbot: attachment not sent", "bot", t.Username, "error", err)
		}
	}
	now := time.Now()
	for chat, at := range t.acked {
		if now.Sub(at) > time.Hour {
			delete(t.acked, chat)
		}
	}
	if _, told := t.acked[m.Chat.ID]; told {
		return // once an hour is enough in a conversation
	}
	if t.acked == nil {
		t.acked = map[int64]time.Time{}
	}
	t.acked[m.Chat.ID] = now
	_ = t.send(m.Chat.ID, t.text("received"), nil)
}

// reply sends the owner's answer, of any kind, to the visitor.
func (t *talk) reply(m telegram.Message) {
	to, ok := visitorOf(m.ReplyTo)
	if !ok {
		_ = t.send(t.Owner, t.text("how"), nil)
		return
	}
	result := "sent"
	if err := t.call("copyMessage", map[string]any{"chat_id": to, "from_chat_id": m.Chat.ID, "message_id": m.ID}, nil); err != nil {
		slog.Warn("chatbot: answer not sent", "bot", t.Username, "error", err)
		result = "not_sent"
	}
	_ = t.send(t.Owner, t.text(result), map[string]any{"reply_parameters": map[string]any{"message_id": m.ID}})
}
