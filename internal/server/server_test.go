package server

import (
	"bufio"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/auth"
	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/jobs"
	"github.com/Mirkomol/RasPiMen/internal/store"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
)

func start(t *testing.T) (*Server, *httptest.Server, *http.Client) {
	t.Helper()
	dir := t.TempDir()
	a, err := auth.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := docker.New("/nonexistent.sock")
	st, err := store.New(dir, d)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Version: "test", Port: "8088", Auth: a, Docker: d, Store: st, Jobs: &jobs.Manager{},
		Metrics: sysinfo.NewCollector(dir), Processes: sysinfo.NewProcesses(dir), Stop: t.Context(),
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>app</title>")}, "assets/a.js": {Data: []byte("1")}},
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return s, srv, &http.Client{Jar: jar, Timeout: 5 * time.Second}
}

func call(t *testing.T, c *http.Client, method, url, body string, header ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func signIn(t *testing.T, s *Server, url string, c *http.Client) {
	t.Helper()
	code, out := call(t, c, "POST", url+"/api/auth/setup", `{"code":"`+s.Auth.SetupCode()+`","password":"long enough"}`)
	if code != 200 {
		t.Fatalf("setup: %d %s", code, out)
	}
}

func TestEveryPrivateRouteNeedsASession(t *testing.T) {
	t.Parallel()
	_, srv, c := start(t)
	for _, route := range []string{
		"GET /api/system/info", "GET /api/system/stream", "GET /api/system/processes", "GET /api/services",
		"GET /api/docker/containers", "GET /api/store/apps", "GET /api/files", "GET /api/files/text",
		"GET /api/files/download", "GET /api/terminal", "GET /api/gpio", "GET /api/network", "GET /api/updates", "GET /api/jobs",
	} {
		method, path, _ := strings.Cut(route, " ")
		if code, out := call(t, c, method, srv.URL+path, ""); code != 401 {
			t.Errorf("%s: %d %s", route, code, out)
		}
	}
}

func TestSessionLifecycle(t *testing.T) {
	t.Parallel()
	s, srv, c := start(t)
	signIn(t, s, srv.URL, c)
	if code, _ := call(t, c, "GET", srv.URL+"/api/system/info", ""); code != 200 {
		t.Fatalf("signed in: %d", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/auth/logout", ""); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := call(t, c, "GET", srv.URL+"/api/system/info", ""); code != 401 {
		t.Fatalf("after logout: %d", code)
	}
}

func TestCrossSiteRequestsAreRejected(t *testing.T) {
	t.Parallel()
	s, srv, c := start(t)
	signIn(t, s, srv.URL, c)
	if code, _ := call(t, c, "POST", srv.URL+"/api/auth/logout", "", "Origin", "http://evil.example"); code != 403 {
		t.Errorf("cross-origin POST: %d", code)
	}
	if code, _ := call(t, c, "GET", srv.URL+"/api/terminal", "", "Origin", "http://evil.example",
		"Connection", "Upgrade", "Upgrade", "websocket", "Sec-WebSocket-Version", "13", "Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ=="); code != 403 {
		t.Errorf("cross-origin terminal: %d", code)
	}
}

func TestErrorsCarryACode(t *testing.T) {
	t.Parallel()
	s, srv, c := start(t)
	signIn(t, s, srv.URL, c)
	for path, want := range map[string]string{
		"/api/docker/containers":         `"code":"docker_unavailable"`,
		"/api/files/text?path=relative":  `"code":"bad_request"`,
		"/api/store/apps/nope/settings":  `"code":"not_found"`,
		"/api/files/text?path=/nope/x/y": `"code":"not_found"`,
	} {
		if code, out := call(t, c, "GET", srv.URL+path, ""); code < 400 || !strings.Contains(out, want) {
			t.Errorf("%s: %d %s", path, code, out)
		}
	}
}

func TestDownloadIsNeverRendered(t *testing.T) {
	t.Parallel()
	s, srv, c := start(t)
	signIn(t, s, srv.URL, c)
	dir := t.TempDir()
	if code, out := call(t, c, "PUT", srv.URL+"/api/files/upload?dir="+dir+"&name=x.html", "<script>"); code != 200 {
		t.Fatalf("upload: %d %s", code, out)
	}
	res, err := c.Get(srv.URL + "/api/files/download?path=" + dir + "/x.html")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") || res.Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("headers: %v", res.Header)
	}
}

func TestLogoutEndsStreams(t *testing.T) {
	t.Parallel()
	s, srv, c := start(t)
	signIn(t, s, srv.URL, c)
	res, err := c.Get(srv.URL + "/api/system/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	r := bufio.NewReader(res.Body)
	if l, _ := r.ReadString('\n'); l != ": open\n" {
		t.Fatalf("first line %q", l)
	}
	call(t, c, "POST", srv.URL+"/api/auth/logout", "")
	if _, err := io.ReadAll(r); err != nil {
		t.Errorf("stream did not end cleanly: %v", err)
	}
}

func TestStaticFallback(t *testing.T) {
	t.Parallel()
	_, srv, c := start(t)
	if code, out := call(t, c, "GET", srv.URL+"/services", ""); code != 200 || !strings.Contains(out, "app") {
		t.Errorf("client route: %d %s", code, out)
	}
	if code, _ := call(t, c, "GET", srv.URL+"/assets/missing.js", ""); code != 404 {
		t.Errorf("missing asset: %d", code)
	}
	if code, _ := call(t, c, "GET", srv.URL+"/api/missing", ""); code != 404 {
		t.Errorf("missing endpoint: %d", code)
	}
}
