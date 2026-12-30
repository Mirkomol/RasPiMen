package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/services"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const token = "123456789:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestTexts(t *testing.T) {
	wrong := regexp.MustCompile("(?i)o['‘’ʻ`]")
	verb := regexp.MustCompile(`%(\[\d\])?[.\d]*[a-z%]`)
	for key, pair := range texts {
		if wrong.MatchString(pair[0]) {
			t.Errorf("%s: write ö instead of o'", key)
		}
		if len(verb.FindAllString(pair[0], -1)) != len(verb.FindAllString(pair[1], -1)) {
			t.Errorf("%s: placeholders differ", key)
		}
	}
	for _, lang := range []string{"uz", "en"} {
		s := Snapshot{Sample: &sysinfo.Sample{}, Containers: []docker.Container{{State: "running"}, {State: "exited"}}}
		s.Info.Disks = []sysinfo.Disk{{Mount: "/", Total: 10, Used: 5}}
		if out := s.status(lang); strings.Contains(out, "%!") {
			t.Error(out)
		}
	}
}

func joined(list []reply) string {
	var out []string
	for _, m := range list {
		out = append(out, m.Text)
	}
	return strings.Join(out, "|")
}

func container(state, status string) Snapshot {
	return Snapshot{Containers: []docker.Container{{ID: "0123456789abcdef", Name: "web", State: state, Status: status}}}
}

func TestContainerWarnings(t *testing.T) {
	w := newWatcher()
	up, down := container("running", "Up 1 hour"), container("exited", "Exited (1) 5 seconds ago")
	steps := []struct {
		snap Snapshot
		want string
	}{
		{down, ""}, {down, ""}, // was already stopped: the owner knows
		{up, ""}, {up, ""},
		{down, ""}, {up, ""}, // a normal restart
		{down, ""}, {down, "🔴"}, {down, ""},
		{Snapshot{DockerErr: docker.ErrUnavailable}, ""}, {Snapshot{DockerErr: docker.ErrUnavailable}, ""}, // unknown, so no "works again"
		{up, ""}, {up, "🟢"}, {up, ""},
		{container("restarting", "Restarting (1)"), ""}, {container("restarting", "Restarting (1)"), "🔴"},
		{Snapshot{}, ""}, {Snapshot{}, ""}, // removed on purpose
	}
	for i, s := range steps {
		got := joined(w.check(s.snap, "en"))
		if (s.want == "") != (got == "") || !strings.HasPrefix(got, s.want) {
			t.Errorf("step %d: got %q, want %q", i, got, s.want)
		}
	}
}

func TestLimitsDoNotFlap(t *testing.T) {
	w := newWatcher()
	hot := func(c float64) Snapshot { return Snapshot{Sample: &sysinfo.Sample{Temp: &c}} }
	var got []string
	for _, c := range []float64{81, 81, 79, 81, 78, 78, 74, 74} {
		for _, m := range w.check(hot(c), "en") {
			got = append(got, m.Text)
		}
	}
	if len(got) != 2 || !strings.Contains(got[0], "81") || !strings.Contains(got[1], "cooled") {
		t.Errorf("got %q", got)
	}
}

func TestDockerDownOnlyWhereItIsUsed(t *testing.T) {
	s := Snapshot{DockerErr: docker.ErrUnavailable}
	if s.dockerDown() {
		t.Error("Docker is not installed here")
	}
	s.Services = []services.Service{{Unit: "docker.service", Active: "failed", Startup: "enabled"}}
	w := newWatcher()
	w.check(s, "en")
	if got := w.check(s, "en"); len(got) != 2 { // Docker itself and its service
		t.Errorf("got %q", got)
	}
}

// fake imitates the parts of the Telegram API that the bot uses.
type fake struct {
	updates chan string
	sent    chan string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text   string
		ChatID int64 `json:"chat_id"`
	}
	if r.Header.Get("Content-Type") == "application/json" {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	result := "true"
	switch {
	case !strings.HasPrefix(r.URL.Path, "/bot"+token+"/"):
		_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
		return
	case strings.HasSuffix(r.URL.Path, "/getMe"):
		result = `{"username":"my_pi_bot"}`
	case strings.HasSuffix(r.URL.Path, "/getUpdates"):
		select {
		case u := <-f.updates:
			result = "[" + u + "]"
		case <-r.Context().Done():
			return
		}
	case strings.HasSuffix(r.URL.Path, "/sendPhoto"):
		if r.FormValue("chat_id") != "7" {
			f.sent <- "WRONG CHAT"
		} else {
			f.sent <- "PHOTO " + r.FormValue("caption")
		}
	case strings.HasSuffix(r.URL.Path, "/sendMessage"), strings.HasSuffix(r.URL.Path, "/editMessageText"):
		if in.ChatID != 7 {
			in.Text = "WRONG CHAT"
		}
		f.sent <- in.Text
	}
	_, _ = w.Write([]byte(`{"ok":true,"result":` + result + `}`))
}

func message(id string, chat, text string) string {
	return `{"update_id":` + id + `,"message":{"text":"` + text + `","chat":{"id":` + chat + `,"type":"private"}}}`
}

func press(id, chat, data string) string {
	return `{"update_id":` + id + `,"callback_query":{"id":"1","data":"` + data + `","from":{"id":` + chat + `},"message":{"message_id":5,"chat":{"id":` + chat + `}}}}`
}

func TestPairingAndAnswers(t *testing.T) {
	f := &fake{updates: make(chan string, 9), sent: make(chan string, 9)}
	srv := httptest.NewServer(f)
	defer srv.Close()
	dir := t.TempDir()
	did := make(chan string, 9)
	b, err := Open(dir, Host{
		Read:      func(context.Context) Snapshot { return container("running", "Up 1 hour") },
		Container: func(_ context.Context, id, action string) error { did <- action + " " + id; return nil },
		Reboot:    func() error { did <- "reboot"; return nil },
		History:   func(string) []sysinfo.Sample { return samples(30) },
		Logs:      func(context.Context, string, int) ([]string, error) { return []string{"\x1b[31mboom\x1b[0m"}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	b.api.Base = srv.URL
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go b.Run(ctx)

	if err := b.Connect(ctx, "not a token", "en"); !errors.Is(err, telegram.ErrBadToken) {
		t.Errorf("malformed token: %v", err)
	}
	if err := b.Connect(ctx, strings.Replace(token, "1", "2", 1), "en"); !errors.Is(err, telegram.ErrBadToken) {
		t.Errorf("unknown token: %v", err)
	}
	if err := b.Connect(ctx, token, "en"); err != nil {
		t.Fatal(err)
	}
	_, code, _ := strings.Cut(b.Status().Link, "?start=")
	f.updates <- message("1", "8", "/start wrong")
	f.updates <- message("2", "8", "/status")
	f.updates <- message("3", "7", "/start "+code)
	f.updates <- message("4", "8", "/start "+code) // the code works once
	f.updates <- message("5", "7", "/docker")
	f.updates <- press("6", "8", "restart:0123456789ab") // a stranger
	f.updates <- press("7", "7", "ask:0123456789ab")
	f.updates <- press("8", "7", "logs:0123456789ab")
	f.updates <- press("9", "7", "restart:0123456789ab")
	f.updates <- press("10", "7", "restart:ffffffffffff")
	now := stamp()
	f.updates <- press("11", "8", "reboot:"+now) // a stranger
	f.updates <- press("12", "7", "reboot:1700000000")
	f.updates <- press("13", "7", "reboot:"+now)
	f.updates <- press("14", "7", "reboot:"+now) // Telegram delivers a press again
	f.updates <- press("15", "7", "chart:hour")
	for _, want := range []string{"connected", "web", "Restart it?", "\n\nboom", "Restarted", "no longer exists", "expired", "is restarting", "expired", "PHOTO 📈 Last hour"} {
		select {
		case got := <-f.sent:
			if !strings.Contains(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
	}
	if len(did) != 2 || <-did != "restart 0123456789abcdef" || <-did != "reboot" {
		t.Error("only a confirmed press of the owner may restart something, and only once")
	}
	if s := b.Status(); !s.Paired || s.Link != "" || s.Username != "my_pi_bot" {
		t.Errorf("status %+v", s)
	}
	info, err := os.Stat(filepath.Join(dir, "telegram.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the token file must be private: %v %v", info, err)
	}
	if again, err := Open(dir, Host{}); err != nil || !again.Status().Paired {
		t.Error("the owner must survive a restart")
	}
	if err := b.Disconnect(); err != nil || b.Status().Connected {
		t.Error("still connected")
	}
}

func TestErrorsHideTheToken(t *testing.T) {
	b := &Bot{api: telegram.Client{Base: "http://127.0.0.1:1"}}
	if err := b.api.Call(t.Context(), token, "getMe", nil, nil); err == nil || strings.Contains(err.Error(), token) {
		t.Errorf("got %v", err)
	}
}

func TestReportTime(t *testing.T) {
	at := func(clock string) time.Time {
		d, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-24 "+clock, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, tt := range []struct {
		now, at, last string
		want          bool
	}{
		{"07:59", "08:00", "2026-12-23", false},
		{"08:00", "08:00", "2026-12-23", true},
		{"08:01", "08:00", "2026-12-24", false},
		{"10:30", "08:00", "", true},
		{"17:00", "08:00", "", false},
		{"08:00", "off", "", false},
	} {
		if got := reportDue(at(tt.now), tt.at, tt.last); got != tt.want {
			t.Errorf("%+v: got %v", tt, got)
		}
	}

	b, _ := Open(t.TempDir(), Host{})
	if !b.takeReport(at("08:00")) || b.takeReport(at("08:01")) {
		t.Error("the report must come once a day")
	}
	for _, bad := range []string{"", "8:00", "25:00", "08:00:00"} {
		if err := b.SetReport(bad); !errors.Is(err, ErrBadTime) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := b.SetReport("09:30"); err != nil || b.Status().Report != "09:30" {
		t.Error("the time was not saved")
	}
}

func TestReport(t *testing.T) {
	if out := container("running", "Up 1 hour").report("en"); !strings.Contains(out, "Everything is fine") {
		t.Error(out)
	}
	if out := container("restarting", "Restarting (1)").report("en"); !strings.Contains(out, "🔴") || strings.Contains(out, "fine") {
		t.Error(out)
	}
}

func samples(n int) []sysinfo.Sample {
	out := []sysinfo.Sample{}
	for i := range n {
		temp := 50 + float64(i%7)
		out = append(out, sysinfo.Sample{Time: time.Now().Add(time.Duration(i-n) * time.Minute).UnixMilli(), CPU: float64(i * 37 % 100), MemUsed: 3, MemTotal: 8, Temp: &temp})
	}
	return out
}

func TestChart(t *testing.T) {
	raw, err := chart("uz", samples(200))
	if err != nil {
		t.Fatal(err)
	}
	if img, err := png.Decode(bytes.NewReader(raw)); err != nil || img.Bounds().Dx() != chartWidth {
		t.Fatalf("%v", err)
	}
	if path := os.Getenv("CHART"); path != "" { // to look at it
		_ = os.WriteFile(path, raw, 0o600)
	}
	if raw, err := chart("uz", samples(1)); raw != nil || err != nil {
		t.Error("one point is not a chart")
	}
}

func TestQuietMode(t *testing.T) {
	b, _ := Open(t.TempDir(), Host{})
	b.settings("en", "mute", "8")
	if left := time.Until(time.Unix(b.current().Muted, 0)); left < 7*time.Hour {
		t.Error(left)
	}
	if b.settings("en", "mute", "0"); b.current().Muted != 0 {
		t.Error("still quiet")
	}
	if b.settings("en", "mute", "9999"); b.current().Muted != 0 {
		t.Error("the button accepts any number")
	}
}

func TestButtonsFit(t *testing.T) {
	s := container("running", "Up 1 hour")
	for _, r := range []reply{home("uz", s), containerList("uz", s)} {
		for _, row := range r.Buttons {
			for _, b := range row {
				if len(b.Data) > 64 || b.Text == "" {
					t.Errorf("%+v", b)
				}
			}
		}
	}
}
