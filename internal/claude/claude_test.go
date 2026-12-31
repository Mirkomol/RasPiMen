package claude

import (
	"errors"
	"testing"
)

func TestParseStatus(t *testing.T) {
	who := target{id: "user:pi", name: "pi"}
	a := parseStatus(who, []byte(`{"loggedIn":true,"email":"a@b.c","loginExpiresAt":"2027-01-28T03:19:00.842Z"}`), nil)
	if a.Err != nil || !a.LoggedIn || a.Email != "a@b.c" || a.Expires.Day() != 28 {
		t.Errorf("got %+v", a)
	}
	a = parseStatus(who, []byte(`{"loggedIn":false,"loginExpiresAt":null}`), errors.New("exit status 1"))
	if a.Err != nil || a.LoggedIn || !a.Expires.IsZero() {
		t.Errorf("signed out: got %+v", a)
	}
	if a = parseStatus(who, nil, errors.New("no such container")); a.Err == nil {
		t.Error("an empty answer is not a state")
	}
}

func TestFindLink(t *testing.T) {
	const link = "https://claude.ai/oauth/authorize?code=true&state=abc"
	if got := findLink([]byte("visit:\r\n\x1b]8;;" + link + "\x07" + link)); got != link {
		t.Errorf("got %q", got)
	}
	if got := findLink([]byte("visit: https://claude.ai/oauth/authorize?code=tr")); got != "" {
		t.Errorf("took half a link: %q", got)
	}
}

// A script stands in for claude, so no real login is touched.
func TestSession(t *testing.T) {
	script := `echo "visit: https://example.test/oauth/authorize?x=1"; printf "Paste code > "; read code; [ "$code" = "good#code" ]`
	for code, want := range map[string]error{"good#code": nil, "bad#code": ErrRefused} {
		s, err := start("sh", "-c", script)
		if err != nil {
			t.Fatal(err)
		}
		if s.URL() != "https://example.test/oauth/authorize?x=1" {
			t.Errorf("link %q", s.URL())
		}
		if err := s.Finish(code); err != want {
			t.Errorf("%s: %v", code, err)
		}
	}
}
