package server

import (
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/coder/websocket"

	"github.com/Mirkomol/RasPiMen/internal/chatbots"
	"github.com/Mirkomol/RasPiMen/internal/files"
	"github.com/Mirkomol/RasPiMen/internal/gpio"
	"github.com/Mirkomol/RasPiMen/internal/network"
	"github.com/Mirkomol/RasPiMen/internal/projects"
	"github.com/Mirkomol/RasPiMen/internal/services"
	"github.com/Mirkomol/RasPiMen/internal/terminal"
	"github.com/Mirkomol/RasPiMen/internal/updates"
)

const smallBody = 64 << 10

// --- authentication ---

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) error {
	_, ok := s.Auth.Session(token(r))
	out := map[string]any{"setupRequired": s.Auth.SetupRequired(), "authenticated": ok}
	if ok {
		out["version"] = s.Version
	}
	return reply(w, out, nil)
}

func (s *Server) openSession(w http.ResponseWriter, r *http.Request, token string, err error) error {
	if err != nil {
		return err
	}
	setSession(w, r, token)
	return done(w, nil)
}

func (s *Server) authSetup(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Code, Password string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	t, err := s.Auth.Setup(clientIP(r), in.Code, in.Password)
	return s.openSession(w, r, t, err)
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Password string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	t, err := s.Auth.Login(clientIP(r), in.Password)
	return s.openSession(w, r, t, err)
}

func (s *Server) authTicket(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Ticket string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	t, err := s.Auth.Redeem(clientIP(r), in.Ticket)
	return s.openSession(w, r, t, err)
}

func (s *Server) authPassword(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Current, Next string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	t, err := s.Auth.ChangePassword(clientIP(r), in.Current, in.Next)
	return s.openSession(w, r, t, err)
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) error {
	setSession(w, r, "")
	return done(w, s.Auth.Logout(token(r)))
}

// --- system ---

func (s *Server) systemInfo(w http.ResponseWriter, r *http.Request) error {
	return reply(w, s.Metrics.Info(r.Context()), nil)
}

func (s *Server) systemHistory(w http.ResponseWriter, r *http.Request) error {
	return reply(w, s.Metrics.History(r.URL.Query().Get("span")), nil)
}

func (s *Server) systemStream(w http.ResponseWriter, r *http.Request) error {
	return s.stream(w, r, func(ctx context.Context, send func(string, any) error) error {
		ch, stop := s.Metrics.Subscribe()
		defer stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case v := <-ch:
				if err := send("sample", v); err != nil {
					return err
				}
			}
		}
	})
}

func (s *Server) processList(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, s.Processes.List(), nil)
}

func (s *Server) processSignal(w http.ResponseWriter, r *http.Request) error {
	pid, err := strconv.Atoi(r.PathValue("pid"))
	var in struct {
		Start uint64
		Force bool
	}
	if err != nil || body(w, r, smallBody, &in) != nil {
		return errBadRequest
	}
	return done(w, s.Processes.Signal(pid, in.Start, in.Force))
}

func (s *Server) power(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Action string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	if s.Jobs.Busy() {
		return &apiError{http.StatusConflict, "job_running", "wait until the running operation finishes"}
	}
	return done(w, services.Power(in.Action))
}

// --- services ---

func (s *Server) serviceList(w http.ResponseWriter, r *http.Request) error {
	list, err := services.List(r.Context())
	return reply(w, list, err)
}

func (s *Server) serviceAction(w http.ResponseWriter, r *http.Request) error {
	return done(w, services.Do(r.Context(), r.PathValue("unit"), r.PathValue("action")))
}

func (s *Server) serviceLogs(w http.ResponseWriter, r *http.Request) error {
	return s.stream(w, r, func(ctx context.Context, send func(string, any) error) error {
		return services.Logs(ctx, r.PathValue("unit"), func(l string) error { return send("line", l) })
	})
}

// --- docker ---

func (s *Server) containerList(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Docker.Containers(r.Context(), true)
	return reply(w, list, err)
}

func (s *Server) containerAction(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.Docker.Do(r.Context(), r.PathValue("id"), r.PathValue("action")))
}

func (s *Server) containerRemove(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.Docker.Remove(r.Context(), r.PathValue("id")))
}

func (s *Server) containerLogs(w http.ResponseWriter, r *http.Request) error {
	return s.stream(w, r, func(ctx context.Context, send func(string, any) error) error {
		return s.Docker.Logs(ctx, r.PathValue("id"), func(l string) error { return send("line", l) })
	})
}

func (s *Server) imageList(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Docker.Images(r.Context())
	return reply(w, list, err)
}

func (s *Server) imageRemove(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.Docker.RemoveImage(r.Context(), r.PathValue("id")))
}

// --- app store ---

func (s *Server) appList(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Store.List(r.Context())
	return reply(w, list, err)
}

func (s *Server) appSettings(w http.ResponseWriter, r *http.Request) error {
	env, err := s.Store.Env(r.PathValue("id"))
	return reply(w, env, err)
}

func (s *Server) startJob(w http.ResponseWriter, kind, title string, fn func(context.Context, io.Writer) error) error {
	j, err := s.Jobs.Start(kind, title, fn)
	if err != nil {
		return err
	}
	return reply(w, j.View(), nil)
}

func (s *Server) appInstall(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Settings map[string]string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	if _, err := s.Docker.Containers(r.Context(), false); err != nil {
		return err
	}
	app, err := s.Store.Prepare(id, in.Settings)
	if err != nil {
		return err
	}
	return s.startJob(w, "app-"+id, app.Name, func(ctx context.Context, out io.Writer) error {
		return s.Store.Install(ctx, out, id)
	})
}

func (s *Server) appUninstall(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Purge bool }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	if err := s.Store.Known(id); err != nil {
		return err
	}
	return s.startJob(w, "app-"+id, id, func(ctx context.Context, out io.Writer) error {
		return s.Store.Uninstall(ctx, out, id, in.Purge)
	})
}

func (s *Server) appAction(w http.ResponseWriter, r *http.Request) error {
	id, action := r.PathValue("id"), r.PathValue("action")
	if err := s.Store.Known(id); err != nil {
		return err
	}
	switch action {
	case "update":
		return s.startJob(w, "app-"+id, id, func(ctx context.Context, out io.Writer) error {
			return s.Store.Update(ctx, out, id)
		})
	case "start", "stop", "restart":
		return s.startJob(w, "app-"+id, id, func(ctx context.Context, out io.Writer) error {
			return s.Store.Power(ctx, out, id, action)
		})
	}
	return errBadRequest
}

// --- projects ---

func (s *Server) projectList(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Projects.List(r.Context())
	return reply(w, list, err)
}

func (s *Server) projectAdd(w http.ResponseWriter, r *http.Request) error {
	var in projects.New
	if err := body(w, r, 1<<20, &in); err != nil {
		return err
	}
	if err := s.Projects.Check(r.Context(), in); err != nil {
		return err
	}
	if in.Token = strings.TrimSpace(in.Token); in.Token != "" {
		if err := s.tokenFree(in.Token); err != nil {
			return err
		}
		var err error
		if in.Bot, err = s.Telegram.Check(r.Context(), in.Token); err != nil {
			return err
		}
	}
	return s.startJob(w, "project-"+in.Name, in.Name, func(ctx context.Context, out io.Writer) error {
		return s.Projects.Add(ctx, out, in)
	})
}

func (s *Server) projectAction(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Purge bool }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	name, action := r.PathValue("name"), r.PathValue("action")
	if err := s.Projects.Known(r.Context(), name, action); err != nil {
		return err
	}
	return s.startJob(w, "project-"+name, name, func(ctx context.Context, out io.Writer) error {
		if action == "remove" {
			return s.Projects.Remove(ctx, out, name, in.Purge)
		}
		return s.Projects.Do(ctx, out, name, action)
	})
}

// --- files ---

func (s *Server) fileList(w http.ResponseWriter, r *http.Request) error {
	p := r.URL.Query().Get("path")
	if p == "" { // start in the terminal user's home
		p = "/home/" + s.TerminalUser
		if info, err := os.Stat(p); s.TerminalUser == "" || err != nil || !info.IsDir() {
			p = "/"
		}
	}
	list, err := files.List(p)
	return reply(w, map[string]any{"path": filepath.Clean(p), "entries": list}, err)
}

func (s *Server) fileRead(w http.ResponseWriter, r *http.Request) error {
	t, err := files.ReadText(r.URL.Query().Get("path"))
	return reply(w, t, err)
}

func (s *Server) fileWrite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path, Content string
		Modified      int64
	}
	if err := body(w, r, files.MaxEdit*3, &in); err != nil {
		return err
	}
	m, err := files.WriteText(in.Path, in.Content, in.Modified)
	return reply(w, map[string]int64{"modified": m}, err)
}

func (s *Server) fileUpload(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	return done(w, files.Upload(q.Get("dir"), q.Get("name"), r.Body, q.Get("overwrite") == "1"))
}

func (s *Server) fileDownload(w http.ResponseWriter, r *http.Request) error {
	p, err := files.Clean(r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	name := filepath.Base(p)
	attach := func(n string) {
		// Always a download: a page stored on the Pi must not run in this origin.
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": n}))
	}
	if info.IsDir() {
		attach(name + ".tar.gz")
		w.Header().Set("Content-Type", "application/gzip")
		if err := files.Archive(w, p); err != nil {
			panic(http.ErrAbortHandler) // makes the browser report a broken download
		}
		return nil
	}
	f, info, err := files.OpenRegular(p)
	if err != nil {
		return err
	}
	defer f.Close()
	attach(name)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", info.ModTime(), f)
	return nil
}

func (s *Server) fileMkdir(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Path string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	return done(w, files.Mkdir(in.Path))
}

func (s *Server) fileRename(w http.ResponseWriter, r *http.Request) error {
	var in struct{ From, To string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	return done(w, files.Rename(in.From, in.To))
}

func (s *Server) fileDelete(w http.ResponseWriter, r *http.Request) error {
	return done(w, files.Delete(r.URL.Query().Get("path")))
}

// --- terminal ---

func (s *Server) terminal(w http.ResponseWriter, r *http.Request) error {
	ws, err := websocket.Accept(w, r, nil) // also checks the Origin header
	if err != nil {
		return nil // Accept has already answered
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.Stop, cancel)()
	slog.Info("terminal opened", "client", clientIP(r))
	if err := terminal.Serve(ctx, ws, s.TerminalUser); err != nil {
		slog.Error("terminal failed", "error", err)
		_ = ws.Close(websocket.StatusInternalError, "cannot start a shell")
	}
	return nil
}

// --- gpio, network, updates, jobs ---

func (s *Server) gpioList(w http.ResponseWriter, r *http.Request) error {
	pins, err := gpio.List(r.Context())
	return reply(w, pins, err)
}

func (s *Server) gpioSet(w http.ResponseWriter, r *http.Request) error {
	pin, err := strconv.Atoi(r.PathValue("pin"))
	var in gpio.Change
	if err != nil || body(w, r, smallBody, &in) != nil {
		return errBadRequest
	}
	return done(w, gpio.Set(r.Context(), pin, in))
}

func (s *Server) networkStatus(w http.ResponseWriter, r *http.Request) error {
	st, err := network.Get(r.Context(), s.Port)
	return reply(w, map[string]any{"status": st, "port": s.Port}, err)
}

func (s *Server) wifiScan(w http.ResponseWriter, r *http.Request) error {
	list, err := network.ScanWifi(r.Context())
	return reply(w, list, err)
}

func (s *Server) wifiConnect(w http.ResponseWriter, r *http.Request) error {
	var in struct{ SSID, Password string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	return done(w, network.ConnectWifi(r.Context(), in.SSID, in.Password))
}

func (s *Server) networkHTTPS(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Enabled bool }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	return done(w, network.SetHTTPS(r.Context(), s.Port, in.Enabled))
}

func (s *Server) updateList(w http.ResponseWriter, r *http.Request) error {
	st, err := updates.List(r.Context())
	return reply(w, st, err)
}

func (s *Server) updateAction(w http.ResponseWriter, r *http.Request) error {
	switch r.PathValue("action") {
	case "refresh":
		return s.startJob(w, "apt", "apt update", updates.Refresh)
	case "upgrade":
		return s.startJob(w, "apt", "apt upgrade", updates.Upgrade)
	}
	return errBadRequest
}

func (s *Server) jobList(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, s.Jobs.List(), nil)
}

func (s *Server) jobStream(w http.ResponseWriter, r *http.Request) error {
	j, ok := s.Jobs.Get(r.PathValue("id"))
	if !ok {
		return &apiError{http.StatusNotFound, "not_found", "no such job"}
	}
	return s.stream(w, r, func(ctx context.Context, send func(string, any) error) error {
		if err := j.Follow(ctx, func(c string) error { return send("output", c) }); err != nil {
			return err
		}
		return send("done", j.View())
	})
}

// --- telegram ---

func (s *Server) telegramStatus(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, s.Bot.Status(), nil)
}

func (s *Server) telegramConnect(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Token, Lang string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	if s.Chatbots.Has(in.Token) || s.Keepers.Has(in.Token) {
		return chatbots.ErrTokenUsed
	}
	err := s.Bot.Connect(r.Context(), in.Token, in.Lang)
	return reply(w, s.Bot.Status(), err)
}

func (s *Server) telegramReport(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Time string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	return done(w, s.Bot.SetReport(in.Time))
}

func (s *Server) telegramDisconnect(w http.ResponseWriter, _ *http.Request) error {
	return done(w, s.Bot.Disconnect())
}

// --- telegram bots of the owner ---

// tokenFree stops two programs from reading the messages of the same bot.
func (s *Server) tokenFree(token string) error {
	if s.Bot.Has(token) || s.Chatbots.Has(token) || s.Keepers.Has(token) {
		return chatbots.ErrTokenUsed
	}
	return nil
}

type botForm struct {
	chatbots.Settings
	Token, Lang string
}

func (s *Server) botList(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, s.Chatbots.List(), nil)
}

func (s *Server) botAdd(w http.ResponseWriter, r *http.Request) error {
	var in botForm
	if err := body(w, r, 1<<20, &in); err != nil {
		return err
	}
	if err := s.tokenFree(in.Token); err != nil {
		return err
	}
	return done(w, s.Chatbots.Add(r.Context(), in.Token, in.Lang, in.Settings))
}

func (s *Server) botUpdate(w http.ResponseWriter, r *http.Request) error {
	var in botForm
	if err := body(w, r, 1<<20, &in); err != nil {
		return err
	}
	return done(w, s.Chatbots.Update(r.Context(), r.PathValue("id"), in.Token, in.Settings))
}

func (s *Server) botRemove(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.Chatbots.Remove(r.PathValue("id")))
}

// --- telegram bots that look after one container ---

func (s *Server) keeperList(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, s.Keepers.List(), nil)
}

func (s *Server) keeperAdd(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Token, Lang, Container string }
	if err := body(w, r, smallBody, &in); err != nil {
		return err
	}
	if err := s.tokenFree(in.Token); err != nil {
		return err
	}
	return done(w, s.Keepers.Add(r.Context(), in.Token, in.Lang, in.Container))
}

func (s *Server) keeperRemove(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.Keepers.Remove(r.PathValue("id")))
}
