package projects

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Mirkomol/RasPiMen/internal/docker"
)

func TestValidate(t *testing.T) {
	empty, ready := t.TempDir(), t.TempDir()
	write(t, filepath.Join(ready, "Dockerfile"), "FROM scratch")
	tests := []struct {
		in   New
		want error
	}{
		{New{Name: "my-bot", Source: "git", URL: "https://github.com/user/repo"}, nil},
		{New{Name: "my-bot", Source: "git", URL: "https://token@github.com/user/repo"}, ErrBadURL},
		{New{Name: "my-bot", Source: "git", URL: "http://github.com/user/repo"}, ErrBadURL},
		{New{Name: "my-bot", Source: "git", URL: "ext::sh -c id"}, ErrBadURL},
		{New{Name: "my-bot", Source: "git", URL: "--upload-pack=id"}, ErrBadURL},
		{New{Name: "my-bot", Source: "git", URL: "file:///etc"}, ErrBadURL},
		{New{Name: "../etc", Source: "compose", Compose: "x"}, ErrBadName},
		{New{Name: "-rf", Source: "compose", Compose: "x"}, ErrBadName},
		{New{Name: "", Source: "compose", Compose: "x"}, ErrBadName},
		{New{Name: "raspimen-jellyfin", Source: "compose", Compose: "x"}, ErrBadName},
		{New{Name: "web", Source: "compose", Compose: " "}, ErrNoFiles},
		{New{Name: "web", Source: "folder", Dir: ready, Port: "8090:80"}, nil},
		{New{Name: "web", Source: "folder", Dir: ready, Port: "80\"\n"}, ErrBadPort},
		{New{Name: "web", Source: "folder", Dir: empty}, ErrNoFiles},
		{New{Name: "web", Source: "folder", Dir: "relative"}, ErrNoFiles},
		{New{Name: "web", Source: "other"}, ErrBadSource},
	}
	for _, tt := range tests {
		if err := validate(tt.in); !errors.Is(err, tt.want) {
			t.Errorf("%+v: got %v, want %v", tt.in, err, tt.want)
		}
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFetchAndForget(t *testing.T) {
	p := Open(t.TempDir(), docker.New("/nonexistent.sock"))
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e, err := p.fetch(t.Context(), io.Discard, New{Name: "web", Source: "compose", Compose: "services: {}", Env: "TOKEN=1"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(e.Dir, ".env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf(".env must be private: %v %v", info, err)
	}

	own := t.TempDir() // a folder of the owner with only a Dockerfile
	write(t, filepath.Join(own, "Dockerfile"), "FROM scratch")
	f, err := p.fetch(t.Context(), io.Discard, New{Name: "own", Source: "folder", Dir: own})
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(own); len(list) != 1 {
		t.Error("the folder of the owner was changed")
	}
	if !readable(f.Files) || strings.HasPrefix(f.Files[0], own) {
		t.Errorf("Compose file %q", f.Files)
	}

	for name, entry := range map[string]project{"web": e, "own": f} {
		if err := p.change(name, &entry); err != nil {
			t.Fatal(err)
		}
		if err := p.forget(name, entry, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(e.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Error("the files of a pasted project must be deleted")
	}
	if !isFile(filepath.Join(own, "Dockerfile")) {
		t.Error("the folder of the owner must never be deleted")
	}
	if all, _ := p.load(); len(all) != 0 {
		t.Errorf("still registered: %v", all)
	}
}

func TestGenerated(t *testing.T) {
	folder := func(files map[string]string) string {
		dir := t.TempDir()
		for name, text := range files {
			write(t, filepath.Join(dir, name), text)
		}
		return dir
	}
	for _, tt := range []struct {
		files     map[string]string
		has, lack string
	}{
		{map[string]string{"Dockerfile": "", "main.py": ""}, "build: .\n", "python"},
		{map[string]string{"bot.py": "", "requirements.txt": ""}, `CMD ["python", "bot.py"]`, "node"},
		{map[string]string{"bot.py": ""}, "FROM python", "pip"},
		{map[string]string{"package.json": `{"scripts":{"start":"node x"}}`}, `CMD ["npm", "start"]`, "python"},
		{map[string]string{"package.json": `{}`, "bot.js": ""}, `CMD ["node", "bot.js"]`, "npm\", \"start"},
	} {
		dir := folder(tt.files)
		if s := generated(dir, "3000"); !runnable(dir) || !strings.Contains(s, tt.has) || strings.Contains(s, tt.lack) || !strings.Contains(s, `- "3000:3000"`) {
			t.Errorf("%v:\n%s", tt.files, s)
		}
	}
	for _, files := range []map[string]string{{}, {"README.md": ""}, {"package.json": `{}`}} {
		if runnable(folder(files)) {
			t.Errorf("%v must not be runnable", files)
		}
	}
	if s := generated(folder(map[string]string{"bot.py": ""}), ""); strings.Contains(s, "ports") {
		t.Error(s)
	}
}

func TestToken(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	write(t, env, "# mine\nA=1\nexport BOT_TOKEN = old\r\nB=2")
	write(t, filepath.Join(dir, "bot.py"), "")
	p := Open(t.TempDir(), docker.New("/nonexistent.sock"))
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e, err := p.fetch(t.Context(), io.Discard, New{Name: "b", Source: "folder", Dir: dir, Token: "1:new", Variable: "BOT_TOKEN", Bot: "my_bot"})
	raw, _ := os.ReadFile(env)
	if err != nil || string(raw) != "# mine\nA=1\nBOT_TOKEN=1:new\nB=2\n" || e.Bot != "my_bot" {
		t.Errorf("%v %q", err, raw)
	}
	if info, _ := os.Stat(env); info.Mode().Perm() != 0o600 {
		t.Error("the token must be private")
	}
	if err := validate(New{Name: "b", Source: "folder", Dir: dir, Token: "x", Variable: "A B"}); !errors.Is(err, ErrBadVariable) {
		t.Error(err)
	}
}

func TestComposeArgs(t *testing.T) {
	got := composeArgs("web", project{Dir: "/srv/web", Files: []string{"/srv/web/a.yml", "/srv/web/b.yml"}}, "up")
	if s := strings.Join(got[3:], " "); s != "--project-name web --project-directory /srv/web --file /srv/web/a.yml --file /srv/web/b.yml up" {
		t.Error(s)
	}
	if slices.Contains(composeArgs("web", project{}, "stop"), "--project-directory") {
		t.Error("without files Compose must find the containers by their labels")
	}
}
