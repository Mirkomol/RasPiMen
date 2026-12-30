package keepers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const token = "123456789:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestTexts(t *testing.T) {
	wrong := regexp.MustCompile("(?i)o['‘’ʻ`]")
	for key, pair := range texts {
		if wrong.MatchString(pair[0]) {
			t.Errorf("%s: write ö instead of o'", key)
		}
		if pair[0] == "" || pair[1] == "" || strings.Count(pair[0], "%") != strings.Count(pair[1], "%") {
			t.Errorf("%s: the languages differ", key)
		}
	}
	for _, r := range reasons {
		if texts[r.key][0] == "" {
			t.Errorf("%s has no text", r.key)
		}
	}
}

func TestErrors(t *testing.T) {
	for line, want := range map[string]string{
		"claude xato: Command failed":            "why_ai",
		"Error: TIMEOUT":                         "why_network",
		"xato: SESSION_REVOKED":                  "why_login",
		"ERROR A wait is required (FLOOD_WAIT)":  "why_flood",
		"ValueError: bad":                        "why_unknown",
		"finished with 0 errors":                 "",
		"level=info msg=change error=<nil>":      "",
		"javob yuborildi":                        "",
		"terrors of the deep":                    "",
		"FATAL heap limit Allocation failed OOM": "why_memory",
	} {
		got := ""
		if isError(line) {
			got, _ = explain(line)
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}

func at(now time.Time, ago time.Duration, text string) docker.Line {
	return docker.Line{Time: now.Add(-ago), Text: text}
}

func TestHealth(t *testing.T) {
	now := time.Now()
	h := read([]docker.Line{
		at(now, 23*time.Hour, "hello"), at(now, 3*time.Hour, "Error: a"), at(now, 3*time.Hour-time.Second, "Error: same moment"),
		at(now, 70*time.Minute, "Error: b"), at(now, time.Minute, "Error: c"),
	}, now)
	if h.picture() != "🟩⬜️⬜️⬜️⬜️⬜️⬜️⬜️⬜️⬜️🟥🟥" || len(h.errors) != 3 {
		t.Errorf("%s %d", h.picture(), len(h.errors))
	}
	if !h.failing(now, time.Time{}) || h.failing(now, now.Add(-2*time.Hour)) || h.failing(now.Add(150*time.Minute), time.Time{}) {
		t.Error("only new errors since the last start count")
	}
}

func TestWatcher(t *testing.T) {
	up, down := &docker.Container{State: "running"}, &docker.Container{State: "exited"}
	w := &watcher{}
	for i, s := range []struct {
		c      *docker.Container
		paused bool
		want   event
	}{
		{up, false, nothing}, {up, false, nothing}, {down, false, nothing}, {up, false, nothing}, // a normal restart
		{down, false, nothing}, {down, false, stopped}, {down, false, nothing}, {up, false, nothing}, {up, false, works},
		{down, true, nothing}, {down, true, nothing}, {up, false, nothing}, {up, false, nothing}, // paused by a person
		{nil, false, nothing}, {nil, false, nothing}, {nil, false, nothing}, {nil, false, nothing}, {nil, false, nothing}, {nil, false, gone},
	} {
		if got := w.state(s.c, s.paused); got != s.want {
			t.Errorf("step %d: got %d, want %d", i, got, s.want)
		}
	}

	w, now := &watcher{}, time.Now()
	w.restarted(now.Add(-time.Hour))
	if w.log([]docker.Line{at(now, 3*time.Minute, "Error: a"), at(now, 2*time.Minute, "Error: b")}, now) != nothing {
		t.Error("two errors are not a series")
	}
	if w.log([]docker.Line{at(now, time.Minute, "Error: c")}, now) != failing || w.log([]docker.Line{at(now, 0, "Error: d")}, now) != nothing {
		t.Error("a series is reported once")
	}
	w.restarted(now)
	later := now.Add(10 * time.Minute)
	if w.log([]docker.Line{at(later, 3*time.Minute, "Error: a"), at(later, 2*time.Minute, "Error: b"), at(later, time.Minute, "Error: c")}, later) != failing {
		t.Error("errors after a restart are news")
	}
}

type host struct {
	mu    sync.Mutex
	state string
	since time.Time
	lines []docker.Line
	did   []string
}

func (h *host) Containers(context.Context, bool) ([]docker.Container, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return []docker.Container{{ID: "0123456789ab", Name: "shop", State: h.state}, {ID: "ffffffffffff", Name: "other", State: "running"}}, nil
}
func (h *host) Started(context.Context, string) (time.Time, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.since, nil
}
func (h *host) Since(_ context.Context, _ string, after time.Time, _ int) (out []docker.Line, _ error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.lines {
		if l.Time.After(after) {
			out = append(out, l)
		}
	}
	return out, nil
}
func (h *host) Do(_ context.Context, id, action string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.did = append(h.did, action+" "+id)
	if h.state, h.since = "running", time.Now(); action == "stop" {
		h.state = "exited"
	}
	return nil
}
func (h *host) set(change func()) { h.mu.Lock(); defer h.mu.Unlock(); change() }
func (h *host) done() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := strings.Join(h.did, ",")
	h.did = nil
	return out
}

type sent struct {
	Chat int64
	Text string
}

type fake struct {
	updates chan string
	sent    chan sent
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text   string
		ChatID int64 `json:"chat_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	result := "true"
	switch r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:] {
	case "getMe":
		result = `{"username":"shop_bot"}`
	case "getUpdates":
		select {
		case u := <-f.updates:
			result = "[" + u + "]"
		case <-r.Context().Done():
			return
		}
	case "sendMessage", "editMessageText":
		f.sent <- sent{in.ChatID, in.Text}
	}
	_, _ = w.Write([]byte(`{"ok":true,"result":` + result + `}`))
}

func (f *fake) write(chat, text string) {
	f.updates <- `{"update_id":1,"message":{"text":"` + text + `","from":{"id":` + chat + `,"first_name":"P` + chat + `"},"chat":{"id":` + chat + `,"type":"private"}}}`
}

func (f *fake) press(chat, data string) {
	f.updates <- `{"update_id":1,"callback_query":{"id":"1","data":"` + data + `","from":{"id":` + chat + `},"message":{"message_id":5,"chat":{"id":` + chat + `}}}}`
}

// expect waits for a message to this chat; others are errors.
func (f *fake) expect(t *testing.T, chat int64, want string) string {
	t.Helper()
	select {
	case got := <-f.sent:
		if got.Chat != chat || !strings.Contains(got.Text, want) {
			t.Fatalf("got %+v, want %d %q", got, chat, want)
		}
		return got.Text
	case <-time.After(5 * time.Second):
		t.Fatalf("no message, want %q", want)
	}
	return ""
}

func TestBot(t *testing.T) {
	f := &fake{updates: make(chan string, 9), sent: make(chan sent, 30)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close) // after the bot has stopped
	h := &host{state: "running", since: time.Now().Add(-time.Hour)}
	dir := t.TempDir()
	m, err := open(t.Context(), dir, h, telegram.Client{Base: srv.URL}, 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Add(t.Context(), token, "en", "missing"); !errors.Is(err, ErrContainer) {
		t.Error(err)
	}
	if err := m.Add(t.Context(), token, "en", "shop"); err != nil {
		t.Fatal(err)
	}
	if err := m.Add(t.Context(), token, "en", "shop"); !errors.Is(err, ErrTokenUsed) || !m.Has(token) {
		t.Error(err)
	}
	code := func() string {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.bots["123456789"].Code
	}
	first := code()
	f.write("9", "/start wrong")
	f.expect(t, 9, "I do not know you yet")
	f.press("9", "restart") // strangers can do nothing
	f.write("9", "hello")
	f.write("7", "/start "+first)
	f.expect(t, 7, "👋 shop")
	f.expect(t, 7, "It works")
	f.write("9", "/start "+first) // the code works once
	f.expect(t, 9, "private")

	f.press("7", "ask")
	f.expect(t, 7, "Restart the program?")
	if got := h.done(); got != "" {
		t.Errorf("nothing was confirmed, but: %s", got)
	}
	f.press("7", "restart")
	f.expect(t, 7, "Working")
	f.expect(t, 7, "Restarted")
	if got := h.done(); got != "restart 0123456789ab" {
		t.Errorf("%q", got)
	}

	f.press("7", "invite")
	f.expect(t, 7, "https://t.me/shop_bot?start="+code())
	f.write("8", "/start "+code())
	f.expect(t, 8, "👋 shop")
	f.expect(t, 7, "P8 joined")
	f.expect(t, 8, "It works")
	f.press("8", "invite")
	f.expect(t, 8, "Only the person")
	f.press("8", "stop")
	f.expect(t, 8, "Working")
	f.expect(t, 7, "P8 paused")
	f.expect(t, 8, "Paused")
	time.Sleep(200 * time.Millisecond)
	if len(f.sent) > 0 {
		t.Errorf("a pause is not a problem: %+v", <-f.sent)
	}
	f.press("8", "start")
	f.expect(t, 8, "Working")
	f.expect(t, 7, "P8 started")
	f.expect(t, 8, "Started")
	h.done()

	time.Sleep(150 * time.Millisecond)
	h.set(func() { h.state = "exited" })
	f.expect(t, 7, "has stopped")
	f.expect(t, 8, "has stopped")
	if got := h.done(); got != "" {
		t.Errorf("repaired without permission: %s", got)
	}
	h.set(func() { h.state = "running" })
	f.expect(t, 7, "works again")
	f.expect(t, 8, "works again")

	f.press("7", "auto")
	f.expect(t, 7, "On: if")
	h.set(func() { h.state = "exited" })
	f.expect(t, 7, "so I started it")
	f.expect(t, 8, "so I started it")
	if got := h.done(); got != "start 0123456789ab" {
		t.Errorf("%q", got)
	}
	time.Sleep(150 * time.Millisecond)
	for len(f.sent) > 0 { // "works again" may come too
		<-f.sent
	}
	series := func(text string) {
		h.set(func() {
			// Later than the last start, which has just happened.
			now := time.Now().Add(2 * time.Minute)
			h.since, h.lines = now.Add(-100*time.Second), []docker.Line{at(now, 90*time.Second, text), at(now, 60*time.Second, text), at(now, 30*time.Second, text)}
		})
	}
	series("claude xato") // a restart cannot help
	if got := f.expect(t, 7, "keeps failing"); !strings.Contains(got, "AI service") {
		t.Error(got)
	}
	f.expect(t, 8, "keeps failing")
	if got := h.done(); got != "" {
		t.Errorf("useless restart: %s", got)
	}

	f.press("7", "remove:7") // the first person stays
	f.expect(t, 7, "P8")
	f.press("7", "remove:8")
	f.expect(t, 7, "P7")
	f.write("8", "hello")
	f.press("7", "errors")
	f.expect(t, 7, "Errors in 24 hours: 3")

	info, err := os.Stat(filepath.Join(dir, "keepers.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the token file must be private: %v %v", info, err)
	}
	again, err := open(t.Context(), dir, h, telegram.Client{Base: "http://127.0.0.1:1"}, time.Hour)
	if err != nil || len(again.List()) != 1 || again.List()[0].People[0] != "P7" || again.List()[0].Link != "" {
		t.Errorf("%+v %v", again.List(), err)
	}
	if err := m.Remove("123456789"); err != nil || len(m.List()) != 0 {
		t.Error("not removed")
	}
}

func TestAutoRestartAfterLostConnection(t *testing.T) {
	now := time.Now()
	h := &host{state: "running", since: now.Add(-time.Hour), lines: []docker.Line{at(now, 3*time.Minute, "Error: TIMEOUT"), at(now, 2*time.Minute, "Error: TIMEOUT"), at(now, time.Minute, "Error: TIMEOUT")}}
	m := &Manager{host: h, path: filepath.Join(t.TempDir(), "k.json"), bots: map[string]config{"1": {Container: "shop", Lang: "en", Auto: true, People: []person{{7, "a"}}}}}
	k, w := &keeper{m: m, id: "1"}, &watcher{read: now.Add(-troubleSpan)}
	k.check(t.Context(), w, m.get("1"))
	if got := h.done(); got != "restart 0123456789ab" || len(k.pending) != 1 {
		t.Errorf("%q %d", got, len(k.pending))
	}
	k.check(t.Context(), w, m.get("1"))
	if got := h.done(); got != "" {
		t.Error("old errors must not cause another restart")
	}
	k.repairs = make([]time.Time, repairsPerDay)
	for i := range k.repairs {
		k.repairs[i] = time.Now()
	}
	if k.repair(t.Context(), "0123456789ab", "restart") {
		t.Error("the number of repairs is limited")
	}
}
