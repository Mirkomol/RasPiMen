package bot

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/claude"
)

func TestClaudeWarnings(t *testing.T) {
	now := time.Now()
	in := func(d time.Duration) claude.Account {
		return claude.Account{ID: "container:web", LoggedIn: true, Expires: now.Add(d)}
	}
	out := claude.Account{ID: "container:web"}
	known := map[string]level{}
	steps := []struct {
		account claude.Account
		want    int
		button  bool
	}{
		{in(20 * 24 * time.Hour), 0, false},
		{in(time.Hour), 1, true}, {in(time.Hour), 0, false},
		{out, 1, true}, {out, 0, false},
		{claude.Account{ID: "container:web", Err: claude.ErrUnknown}, 0, false},
		{in(20 * 24 * time.Hour), 1, false},
	}
	for i, s := range steps {
		got := claudeWarnings(known, []claude.Account{s.account}, "uz", now)
		if len(got) != s.want || s.want == 1 && (got[0].Buttons != nil) != s.button {
			t.Errorf("step %d: %+v", i, got)
		}
	}
}

func TestClaudeCode(t *testing.T) {
	if !codePattern.MatchString("abcDEF123_-x#ZLfaV7tKV-pJfj") {
		t.Error("a code was not recognised")
	}
	for _, s := range []string{"/status", "📊 Holat", "salom#dunyo", "a b#cdefghij"} {
		if codePattern.MatchString(s) {
			t.Errorf("%q is not a code", s)
		}
	}
}

// fakeClaude is one signed-out login that accepts any code.
type fakeClaude struct{ got chan string }

func (f fakeClaude) Accounts(context.Context) []claude.Account {
	a := claude.Account{ID: "container:web"}
	if len(f.got) > 0 {
		a.LoggedIn, a.Email = true, "other@example.test"
	}
	return []claude.Account{a}
}
func (f fakeClaude) Login(context.Context, string) (claude.Session, error) { return f, nil }
func (f fakeClaude) URL() string                                           { return "https://example.test/oauth/authorize" }
func (f fakeClaude) Finish(code string) error                              { f.got <- code; return nil }
func (f fakeClaude) Close()                                                {}

func TestClaudeSignIn(t *testing.T) {
	f := &fake{updates: make(chan string, 9), sent: make(chan string, 9)}
	srv := httptest.NewServer(f)
	defer srv.Close()
	dir := t.TempDir()
	logins := fakeClaude{got: make(chan string, 2)}
	saved := `{"token":"` + token + `","lang":"en","chat":7,"emails":{"container:web":"me@example.test"}}`
	if err := os.WriteFile(filepath.Join(dir, "telegram.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir, Host{Claude: logins, Read: func(context.Context) Snapshot {
		s := Snapshot{}
		s.Info.UptimeSeconds = bootWindow // not a fresh start
		return s
	}})
	if err != nil {
		t.Fatal(err)
	}
	b.api.Base = srv.URL
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go b.Run(ctx)

	expect := func(want string) {
		t.Helper()
		select {
		case got := <-f.sent:
			if !strings.Contains(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no answer, wanted " + want)
		}
	}
	expect("Signed out") // the warning
	f.updates <- press("1", "8", "cllogin:container:web")
	f.updates <- press("2", "7", "cllogin:container:web")
	expect("me@example.test")
	f.updates <- message("3", "8", "abcdefgh12#abcdefgh12") // a stranger
	f.updates <- message("4", "7", "abcdefgh12#abcdefgh12")
	expect("Another account")
	f.updates <- message("5", "7", "abcdefgh12#abcdefgh12")
	expect("too late")
	if len(logins.got) != 1 {
		t.Error("the code must reach claude once, from the owner only")
	}
}
