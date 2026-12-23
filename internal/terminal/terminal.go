// Package terminal connects a browser terminal to a login shell.
package terminal

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

type resize struct {
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

func shell(user string) *exec.Cmd {
	if os.Geteuid() == 0 {
		// A normal login: commands run as the user, not as root.
		if user == "" {
			user = "root"
		}
		return exec.Command("su", "-l", "--", user)
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	return exec.Command(sh, "-l")
}

// Serve runs a shell until either side closes. Binary messages carry terminal
// data, text messages carry window sizes.
func Serve(ctx context.Context, ws *websocket.Conn, user string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := shell(user)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		return err
	}
	defer func() {
		tty.Close() // hangs up the shell
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}()

	go func() {
		defer cancel()
		buf := make([]byte, 32*1024)
		for {
			n, err := tty.Read(buf)
			if n > 0 && ws.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
				return
			}
			if err != nil {
				_ = ws.Close(websocket.StatusNormalClosure, "shell exited")
				return
			}
		}
	}()
	for {
		kind, data, err := ws.Read(ctx)
		if err != nil {
			return nil
		}
		if kind == websocket.MessageBinary {
			if _, err := tty.Write(data); err != nil {
				return nil
			}
			continue
		}
		var size resize
		if json.Unmarshal(data, &size) == nil && size.Cols > 0 && size.Rows > 0 {
			_ = pty.Setsize(tty, &pty.Winsize{Cols: size.Cols, Rows: size.Rows})
		}
	}
}
