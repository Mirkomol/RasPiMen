package bot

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
	"testing"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/services"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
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

func container(state, status string) Snapshot {
	return Snapshot{Containers: []docker.Container{{Name: "web", State: state, Status: status}}}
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
		got := strings.Join(w.check(s.snap, "en"), "|")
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
		got = append(got, w.check(hot(c), "en")...)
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
	_ = json.NewDecoder(r.Body).Decode(&in)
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
	case strings.HasSuffix(r.URL.Path, "/sendMessage"):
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

func TestPairingAndAnswers(t *testing.T) {
	f := &fake{updates: make(chan string, 9), sent: make(chan string, 9)}
	srv := httptest.NewServer(f)
	defer srv.Close()
	dir := t.TempDir()
	b, err := Open(dir, func(context.Context) Snapshot { return container("running", "Up 1 hour") })
	if err != nil {
		t.Fatal(err)
	}
	b.api = srv.URL
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go b.Run(ctx)

	if err := b.Connect(ctx, "not a token", "en"); !errors.Is(err, ErrBadToken) {
		t.Errorf("malformed token: %v", err)
	}
	if err := b.Connect(ctx, strings.Replace(token, "1", "2", 1), "en"); !errors.Is(err, ErrBadToken) {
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
	for _, want := range []string{"connected", "web"} {
		select {
		case got := <-f.sent:
			if !strings.Contains(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
	}
	if s := b.Status(); !s.Paired || s.Link != "" || s.Username != "my_pi_bot" {
		t.Errorf("status %+v", s)
	}
	info, err := os.Stat(filepath.Join(dir, "telegram.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the token file must be private: %v %v", info, err)
	}
	if again, err := Open(dir, nil); err != nil || !again.Status().Paired {
		t.Error("the owner must survive a restart")
	}
	if err := b.Disconnect(); err != nil || b.Status().Connected {
		t.Error("still connected")
	}
}

func TestErrorsHideTheToken(t *testing.T) {
	b := &Bot{api: "http://127.0.0.1:1"}
	if err := b.call(t.Context(), token, "getMe", nil, nil); err == nil || strings.Contains(err.Error(), token) {
		t.Errorf("got %v", err)
	}
}
