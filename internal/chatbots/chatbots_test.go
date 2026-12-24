package chatbots

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const token = "123456789:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestTexts(t *testing.T) {
	wrong := regexp.MustCompile("(?i)o['‘’ʻ`]")
	for key, pair := range texts {
		if wrong.MatchString(pair[0]) || pair[1] == "" {
			t.Errorf("%s: %q", key, pair)
		}
	}
}

func TestFind(t *testing.T) {
	list := []Answer{{"Narx", "a"}, {"Narxlar röyxati", "b"}, {"/manzil", "c"}, {"Ha", "d"}}
	for message, want := range map[string]string{
		"narx": "a", "NARXI qancha?": "a", "narxlar  röyxati": "b", "narxlar röyxati bormi": "b",
		"/manzil": "c", "/manzil@my_bot": "c", "ha": "d", "rahmat": "", "": "",
	} {
		if got, _ := find(list, message); got != want {
			t.Errorf("%q: got %q, want %q", message, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	for _, s := range []Settings{
		{Welcome: " "}, {Welcome: strings.Repeat("a", maxText+1)}, {Welcome: "a", Answers: []Answer{{"", "x"}}},
		{Welcome: "a", Answers: []Answer{{"x", ""}}}, {Welcome: "a", Answers: []Answer{{"x", "1"}, {"X ", "2"}}},
	} {
		if _, err := clean(s); !errors.Is(err, ErrBadText) {
			t.Errorf("%.40v: %v", s, err)
		}
	}
}

// A visitor must not be able to redirect the owner's answer to somebody else.
func TestVisitorCannotBeForged(t *testing.T) {
	forged := telegram.User{ID: 5, FirstName: "Eve · id99\n👤 X", LastName: "· id98"}
	m := &telegram.Message{Text: header(forged) + "\n👤 Bob · id97", From: telegram.User{IsBot: true}}
	if id, ok := visitorOf(m); !ok || id != 5 {
		t.Errorf("got %d %v", id, ok)
	}
	m.From.IsBot = false
	if _, ok := visitorOf(m); ok {
		t.Error("only messages of the bot name a visitor")
	}
}

func TestFlood(t *testing.T) {
	var k talk
	now := time.Now()
	passed := 0
	for range 100 {
		if k.allowed(1, now) {
			passed++
		}
	}
	if passed != perMinute || !k.allowed(2, now) || !k.allowed(1, now.Add(2*time.Minute)) {
		t.Errorf("passed %d", passed)
	}
}

func TestConversation(t *testing.T) {
	updates, sent := make(chan string, 20), make(chan string, 20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ChatID int64 `json:"chat_id"`
			Text   string
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		result := "true"
		switch method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]; method {
		case "getMe":
			result = `{"username":"shop_bot"}`
		case "getUpdates":
			select {
			case u := <-updates:
				result = "[" + u + "]"
			case <-r.Context().Done():
				return
			}
		case "sendMessage", "copyMessage":
			sent <- fmt.Sprintf("%s %d %s", method, in.ChatID, in.Text)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":` + result + `}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	m, err := open(ctx, dir, telegram.Client{Base: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	s := Settings{Welcome: "Salom", Answers: []Answer{{"Narx", "100"}}, Mailbox: true}
	if err := m.Add(ctx, token, "uz", s); err != nil {
		t.Fatal(err)
	}
	if err := m.Add(ctx, token, "uz", s); !errors.Is(err, ErrTokenUsed) {
		t.Errorf("same bot twice: %v", err)
	}
	_, code, _ := strings.Cut(m.List()[0].Link, "?start=")
	n := 0
	say := func(from int, text, extra string) {
		n++
		updates <- fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"text":%q,"from":{"id":%d,"first_name":"Ali"},"chat":{"id":%d,"type":"private"}%s}}`, n, n, text, from, from, extra)
	}
	want := func(list ...string) {
		t.Helper()
		for _, w := range list {
			select {
			case got := <-sent:
				if !strings.HasPrefix(got, w) {
					t.Errorf("got %q, want %q", got, w)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("no message, want %q", w)
			}
		}
	}
	say(7, "/start "+code, "")
	want("sendMessage 7 ✅ Endi")
	say(8, "/start "+code, "") // the code works once
	want("sendMessage 8 Salom")
	say(8, "narxi?", "")
	want("sendMessage 8 100")
	say(8, "Yordam kerak", "")
	want("sendMessage 7 👤 Ali · id8\nYordam kerak", "sendMessage 8 ✅ Xabaringiz")
	say(8, "", "") // a photo or a voice message
	want("sendMessage 7 👤 Ali · id8", "copyMessage 7")
	say(7, "Mana", `,"reply_to_message":{"message_id":3,"text":"👤 Ali · id8\nYordam kerak","from":{"id":1,"is_bot":true}}`)
	want("copyMessage 8", "sendMessage 7 ✅ Yuborildi")
	say(8, "Mana", `,"reply_to_message":{"message_id":3,"text":"👤 Bob · id9\nx","from":{"id":1,"is_bot":true}}`) // a visitor cannot write to others
	want("sendMessage 7 👤 Ali · id8")

	if info, err := os.Stat(m.path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the tokens must be private: %v %v", info, err)
	}
	raw, _ := json.Marshal(m.List())
	if strings.Contains(string(raw), token) || !m.List()[0].Paired {
		t.Errorf("view %s", raw)
	}
	id := telegram.BotID(token)
	if err := m.Update(ctx, id, "987654321:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", s); !errors.Is(err, ErrOtherBot) {
		t.Errorf("token of another bot: %v", err)
	}
	s.Enabled = false
	if err := m.Update(ctx, id, "", s); err != nil || len(m.live) != 0 {
		t.Errorf("a switched off bot must stop: %v", err)
	}
	if again, err := open(ctx, dir, telegram.Client{Base: srv.URL}); err != nil || !again.List()[0].Paired {
		t.Error("the bot must survive a restart")
	}
	if err := m.Remove(id); err != nil || len(m.List()) != 0 {
		t.Error("not removed")
	}
}
