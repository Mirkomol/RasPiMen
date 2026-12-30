// Package server exposes the panel's HTTP API and the embedded interface.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/auth"
	"github.com/Mirkomol/RasPiMen/internal/bot"
	"github.com/Mirkomol/RasPiMen/internal/chatbots"
	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/files"
	"github.com/Mirkomol/RasPiMen/internal/gpio"
	"github.com/Mirkomol/RasPiMen/internal/jobs"
	"github.com/Mirkomol/RasPiMen/internal/keepers"
	"github.com/Mirkomol/RasPiMen/internal/network"
	"github.com/Mirkomol/RasPiMen/internal/projects"
	"github.com/Mirkomol/RasPiMen/internal/run"
	"github.com/Mirkomol/RasPiMen/internal/services"
	"github.com/Mirkomol/RasPiMen/internal/store"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const cookieName = "raspimen_session"

type Server struct {
	Version      string
	Port         string
	TerminalUser string
	Auth         *auth.Manager
	Metrics      *sysinfo.Collector
	Processes    *sysinfo.Processes
	Docker       *docker.Client
	Store        *store.Store
	Projects     *projects.Projects
	Jobs         *jobs.Manager
	Bot          *bot.Bot
	Chatbots     *chatbots.Manager
	Keepers      *keepers.Manager
	Telegram     telegram.Client
	Web          fs.FS
	Stop         context.Context // ends open streams when the server shuts down
}

type handler func(w http.ResponseWriter, r *http.Request) error

// Handler builds the router. Everything under /api needs a session except the
// routes registered with public.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	public := func(pattern string, h handler) { mux.HandleFunc(pattern, s.wrap(h)) }
	private := func(pattern string, h handler) { mux.HandleFunc(pattern, s.wrap(s.signedIn(h))) }

	public("GET /api/auth/status", s.authStatus)
	public("POST /api/auth/setup", s.authSetup)
	public("POST /api/auth/login", s.authLogin)
	public("POST /api/auth/ticket", s.authTicket)
	private("POST /api/auth/logout", s.authLogout)
	private("POST /api/auth/password", s.authPassword)

	private("GET /api/system/info", s.systemInfo)
	private("GET /api/system/history", s.systemHistory)
	private("GET /api/system/stream", s.systemStream)
	private("GET /api/system/processes", s.processList)
	private("POST /api/system/processes/{pid}/signal", s.processSignal)
	private("POST /api/system/power", s.power)

	private("GET /api/services", s.serviceList)
	private("GET /api/services/{unit}/logs", s.serviceLogs)
	private("POST /api/services/{unit}/{action}", s.serviceAction)

	private("GET /api/docker/containers", s.containerList)
	private("GET /api/docker/containers/{id}/logs", s.containerLogs)
	private("POST /api/docker/containers/{id}/{action}", s.containerAction)
	private("DELETE /api/docker/containers/{id}", s.containerRemove)
	private("GET /api/docker/images", s.imageList)
	private("DELETE /api/docker/images/{id}", s.imageRemove)

	private("GET /api/store/apps", s.appList)
	private("GET /api/store/apps/{id}/settings", s.appSettings)
	private("POST /api/store/apps/{id}/install", s.appInstall)
	private("POST /api/store/apps/{id}/uninstall", s.appUninstall)
	private("POST /api/store/apps/{id}/{action}", s.appAction)

	private("GET /api/projects", s.projectList)
	private("POST /api/projects", s.projectAdd)
	private("POST /api/projects/{name}/{action}", s.projectAction)

	private("GET /api/files", s.fileList)
	private("DELETE /api/files", s.fileDelete)
	private("GET /api/files/text", s.fileRead)
	private("PUT /api/files/text", s.fileWrite)
	private("PUT /api/files/upload", s.fileUpload)
	private("GET /api/files/download", s.fileDownload)
	private("POST /api/files/mkdir", s.fileMkdir)
	private("POST /api/files/rename", s.fileRename)

	private("GET /api/terminal", s.terminal)
	private("GET /api/gpio", s.gpioList)
	private("POST /api/gpio/{pin}", s.gpioSet)
	private("GET /api/network", s.networkStatus)
	private("GET /api/network/wifi", s.wifiScan)
	private("POST /api/network/wifi", s.wifiConnect)
	private("POST /api/network/https", s.networkHTTPS)
	private("GET /api/updates", s.updateList)
	private("POST /api/updates/{action}", s.updateAction)
	private("GET /api/bots", s.botList)
	private("POST /api/bots", s.botAdd)
	private("PUT /api/bots/{id}", s.botUpdate)
	private("DELETE /api/bots/{id}", s.botRemove)
	private("GET /api/keepers", s.keeperList)
	private("POST /api/keepers", s.keeperAdd)
	private("DELETE /api/keepers/{id}", s.keeperRemove)
	private("GET /api/telegram", s.telegramStatus)
	private("POST /api/telegram", s.telegramConnect)
	private("PUT /api/telegram/report", s.telegramReport)
	private("DELETE /api/telegram", s.telegramDisconnect)
	private("GET /api/jobs", s.jobList)
	private("GET /api/jobs/{id}/stream", s.jobStream)

	public("/api/", func(http.ResponseWriter, *http.Request) error {
		return &apiError{http.StatusNotFound, "not_found", "no such endpoint"}
	})
	mux.HandleFunc("/", s.static)

	// Rejects state-changing requests that other sites send through the browser.
	return headers(http.NewCrossOriginProtection().Handler(mux))
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		// xterm.js adds its own style elements.
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if info, err := fs.Stat(s.Web, name); err != nil || info.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		name = "index.html" // client-side routes
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFileFS(w, r, s.Web, name)
}

type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Message }

var errBadRequest = &apiError{http.StatusBadRequest, "bad_request", "invalid request"}

// known maps package errors to a status and a code the interface translates.
var known = []struct {
	err    error
	status int
	code   string
}{
	{auth.ErrSetupDone, 409, "setup_done"},
	{auth.ErrSetupNeeded, 409, "setup_needed"},
	{auth.ErrBadSetupCode, 403, "bad_setup_code"},
	{auth.ErrBadPassword, 403, "bad_password"},
	{auth.ErrBadTicket, 403, "bad_ticket"},
	{auth.ErrWeakPassword, 400, "weak_password"},
	{auth.ErrRateLimited, 429, "rate_limited"},
	{telegram.ErrBadToken, 400, "bad_token"},
	{chatbots.ErrTokenUsed, 409, "token_used"},
	{keepers.ErrTokenUsed, 409, "token_used"},
	{keepers.ErrTooMany, 400, "too_many"},
	{keepers.ErrUnknown, 404, "not_found"},
	{keepers.ErrContainer, 400, "no_container"},
	{chatbots.ErrOtherBot, 400, "token_other"},
	{chatbots.ErrBadText, 400, "bad_text"},
	{chatbots.ErrTooMany, 400, "too_many"},
	{chatbots.ErrUnknown, 404, "not_found"},
	{bot.ErrBadTime, 400, "bad_time"},
	{telegram.ErrUnreachable, 502, "telegram_unreachable"},
	{docker.ErrUnavailable, 503, "docker_unavailable"},
	{docker.ErrBadID, 400, "bad_request"},
	{docker.ErrBadAction, 400, "bad_request"},
	{services.ErrBadUnit, 400, "bad_request"},
	{services.ErrBadAction, 400, "bad_request"},
	{services.ErrSelf, 409, "service_self"},
	{store.ErrUnknownApp, 404, "not_found"},
	{store.ErrInstalled, 409, "app_installed"},
	{store.ErrNotInstalled, 409, "app_not_installed"},
	{store.ErrPortBusy, 409, "port_busy"},
	{store.ErrBadValue, 400, "bad_value"},
	{projects.ErrBadName, 400, "bad_project_name"},
	{projects.ErrBadURL, 400, "bad_git_url"},
	{projects.ErrBadVariable, 400, "bad_variable"},
	{projects.ErrBadPort, 400, "bad_port"},
	{projects.ErrBadSource, 400, "bad_request"},
	{projects.ErrBadAction, 400, "bad_request"},
	{projects.ErrExists, 409, "project_exists"},
	{projects.ErrFolderExists, 409, "project_folder_exists"},
	{projects.ErrNoFiles, 400, "project_no_files"},
	{projects.ErrNotManaged, 409, "project_not_managed"},
	{projects.ErrUnknown, 404, "not_found"},
	{files.ErrBadPath, 400, "bad_request"},
	{files.ErrBadName, 400, "bad_name"},
	{files.ErrProtected, 403, "path_protected"},
	{files.ErrExists, 409, "file_exists"},
	{files.ErrTooLarge, 413, "file_too_large"},
	{files.ErrBinary, 415, "file_binary"},
	{files.ErrChanged, 409, "file_changed"},
	{files.ErrNotFile, 400, "bad_request"},
	{sysinfo.ErrProtected, 403, "process_protected"},
	{sysinfo.ErrGone, 404, "process_gone"},
	{gpio.ErrBadPin, 400, "bad_request"},
	{network.ErrBadSSID, 400, "bad_wifi"},
	{network.ErrServeUsed, 409, "serve_used"},
	{jobs.ErrBusy, 409, "job_busy"},
	{run.ErrNotInstalled, 501, "tool_missing"},
	{fs.ErrNotExist, 404, "not_found"},
	{fs.ErrPermission, 403, "forbidden"},
}

func describe(err error) *apiError {
	var api *apiError
	if errors.As(err, &api) {
		return api
	}
	for _, k := range known {
		if errors.Is(err, k.err) {
			return &apiError{k.status, k.code, err.Error()}
		}
	}
	return &apiError{http.StatusInternalServerError, "internal", err.Error()}
}

// wrap turns returned errors into JSON and records every change in the log.
func (s *Server) wrap(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/files/download") {
			w.Header().Set("Cache-Control", "no-store")
		}
		err := h(w, r)
		change := r.Method != http.MethodGet && r.Method != http.MethodHead
		if err == nil {
			if change {
				slog.Info("change", "method", r.Method, "path", r.URL.Path, "client", clientIP(r))
			}
			return
		}
		if r.Context().Err() != nil {
			return
		}
		e := describe(err)
		if change || e.Status >= 500 {
			slog.Warn("request failed", "method", r.Method, "path", r.URL.Path, "client", clientIP(r), "error", err)
		}
		writeJSON(w, e.Status, map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
	}
}

// signedIn also ties the request to the session, so that signing out closes
// open terminals and streams.
func (s *Server) signedIn(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		session, ok := s.Auth.Session(token(r))
		if !ok {
			return &apiError{http.StatusUnauthorized, "unauthorized", "sign in first"}
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(session, cancel)()
		return h(w, r.WithContext(ctx))
	}
}

func token(r *http.Request) string {
	if c, err := r.Cookie(cookieName); err == nil {
		return c.Value
	}
	return ""
}

func loopback(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// clientIP trusts forwarding headers only from a proxy on the Pi itself, such as
// tailscale serve.
func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" && loopback(r) {
		parts := strings.Split(fwd, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func setSession(w http.ResponseWriter, r *http.Request, value string) {
	c := &http.Cookie{
		Name: cookieName, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: loopback(r) && r.Header.Get("X-Forwarded-Proto") == "https",
		MaxAge: int(auth.SessionTTL / time.Second),
	}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func reply(w http.ResponseWriter, v any, err error) error {
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

func done(w http.ResponseWriter, err error) error {
	return reply(w, map[string]bool{"ok": true}, err)
}

func body(w http.ResponseWriter, r *http.Request, limit int64, into any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if err := dec.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		return errBadRequest
	}
	return nil
}

// stream sends server-sent events until fn returns. A comment every 20 seconds
// keeps proxies from closing a quiet connection.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, send func(event string, v any) error) error) error {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.Stop, cancel)()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)

	type event struct {
		name string
		data any
	}
	events := make(chan event)
	result := make(chan error, 1)
	go func() {
		result <- fn(ctx, func(name string, v any) error {
			select {
			case events <- event{name, v}:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	write := func(e event) error {
		raw, err := json.Marshal(e.data)
		if err != nil {
			return err
		}
		if _, err = io.WriteString(w, "event: "+e.name+"\ndata: "+string(raw)+"\n\n"); err != nil {
			return err
		}
		return rc.Flush()
	}
	if _, err := io.WriteString(w, ": open\n\n"); err != nil {
		return nil
	}
	_ = rc.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case e := <-events:
			if write(e) != nil {
				return nil
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return nil
			}
		case err := <-result:
			if ctx.Err() != nil {
				return nil
			}
			// "end" tells the browser not to reconnect.
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			_ = write(event{"end", map[string]string{"error": msg}})
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}
