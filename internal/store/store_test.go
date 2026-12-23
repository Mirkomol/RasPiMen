package store

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Mirkomol/RasPiMen/internal/docker"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(t.TempDir(), docker.New("/nonexistent.sock"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Every template must be complete, translated and consistent with its Compose file.
func TestCatalog(t *testing.T) {
	s := newStore(t)
	if len(s.apps) == 0 {
		t.Fatal("empty catalog")
	}
	variable := regexp.MustCompile(`\$\{([A-Z_]+)`)
	for id, a := range s.apps {
		raw, err := catalog.ReadFile("apps/" + id + "/compose.yml")
		if err != nil {
			t.Fatal(err)
		}
		compose := string(raw)
		if a.Name == "" || a.Icon == "" || a.Category == "" || a.Website == "" || a.WebPort == "" || a.MinMemoryMB == 0 {
			t.Errorf("%s: missing metadata", id)
		}
		texts := []Text{a.Description}
		if a.Notes != nil {
			texts = append(texts, *a.Notes)
		}
		keys := map[string]bool{}
		for _, f := range a.Fields {
			keys[f.Key] = true
			if !f.Hidden {
				texts = append(texts, f.Label)
			}
			if !strings.Contains(compose, "${"+f.Key) {
				t.Errorf("%s: %s is not used in compose.yml", id, f.Key)
			}
		}
		for _, x := range texts {
			if x.UZ == "" || x.EN == "" {
				t.Errorf("%s: missing translation %+v", id, x)
			}
			if regexp.MustCompile(`(?i)o['‘’ʻ\x60]`).MatchString(x.UZ) {
				t.Errorf("%s: use ö in Uzbek text: %s", id, x.UZ)
			}
		}
		for _, m := range variable.FindAllStringSubmatch(compose, -1) {
			if !keys[m[1]] {
				t.Errorf("%s: ${%s} has no field", id, m[1])
			}
		}
		if !strings.Contains(compose, "restart: unless-stopped") {
			t.Errorf("%s: must restart unless stopped", id)
		}
		if _, _, err := settings(a, nil, nil); err != nil {
			t.Errorf("%s: defaults are not enough: %v", id, err)
		}
	}
}

func TestSettings(t *testing.T) {
	a := App{Fields: []Field{{Key: "PORT", Type: "port", Default: "1"}, {Key: "PW", Type: "password", Generate: true}, {Key: "DB", Hidden: true, Generate: true}}}
	env, ports, err := settings(a, map[string]string{"PORT": "8080", "PW": "a$b", "DB": "injected"}, map[string]string{"DB": "old"})
	if err != nil || env != "PORT='8080'\nPW='a$b'\nDB='old'\n" || len(ports) != 1 || ports[0] != 8080 {
		t.Errorf("env=%q ports=%v err=%v", env, ports, err)
	}
	for _, bad := range []map[string]string{{"PORT": "0"}, {"PORT": "x"}, {"PW": "a\nB=1"}, {"PW": "a'b"}} {
		if _, _, err := settings(a, bad, nil); !errors.Is(err, ErrBadValue) {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
}

func TestPrepare(t *testing.T) {
	s := newStore(t)
	if _, err := s.Prepare("../x", nil); !errors.Is(err, ErrUnknownApp) {
		t.Fatalf("unknown app: %v", err)
	}
	if _, err := s.Prepare("uptime-kuma", map[string]string{"PORT": "39517"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(s.path("uptime-kuma"), ".env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("env file: %v %v", info, err)
	}
	if _, err := s.Prepare("uptime-kuma", nil); !errors.Is(err, ErrInstalled) {
		t.Errorf("second install: %v", err)
	}
	items, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.ID == "uptime-kuma" && (!it.Installed || it.State != "stopped" || it.Port != "39517") {
			t.Errorf("item = %+v", it)
		}
	}
}
