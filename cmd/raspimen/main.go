// Command raspimen is a web control panel for a Raspberry Pi.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/auth"
	"github.com/Mirkomol/RasPiMen/internal/bot"
	"github.com/Mirkomol/RasPiMen/internal/chatbots"
	"github.com/Mirkomol/RasPiMen/internal/claude"
	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/jobs"
	"github.com/Mirkomol/RasPiMen/internal/keepers"
	"github.com/Mirkomol/RasPiMen/internal/network"
	"github.com/Mirkomol/RasPiMen/internal/projects"
	"github.com/Mirkomol/RasPiMen/internal/server"
	"github.com/Mirkomol/RasPiMen/internal/services"
	"github.com/Mirkomol/RasPiMen/internal/store"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
	"github.com/Mirkomol/RasPiMen/internal/updates"
	"github.com/Mirkomol/RasPiMen/web"
)

var version = "dev" // set by the build

const usage = `Usage: raspimen <command> [flags]

Commands:
  serve            run the panel
  setup-code       print the one-time code for creating the password
  ticket           print a one-minute sign-in ticket for the desktop app
  reset-password   remove the password and print a new setup code
  version          print the version

Flags:
`

func main() {
	if err := cli(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "raspimen:", err)
		os.Exit(1)
	}
}

func cli(args []string) error {
	command := "help"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("raspimen", flag.ContinueOnError)
	addr := fs.String("addr", ":8088", "address to listen on")
	data := fs.String("data", "/var/lib/raspimen", "data directory")
	user := fs.String("user", "", "system user for the terminal and file manager start folder")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	switch command {
	case "serve":
		return serve(*addr, *data, *user)
	case "version":
		fmt.Println(version)
		return nil
	case "setup-code":
		m, err := auth.Open(*data)
		if err != nil {
			return err
		}
		if !m.SetupRequired() {
			return errors.New("the password is already set; use reset-password to start over")
		}
		fmt.Println(m.SetupCode())
		return nil
	case "ticket":
		secret, err := auth.IssueTicket(*data)
		if err != nil {
			return err
		}
		fmt.Println(secret)
		return nil
	case "reset-password":
		m, err := auth.Open(*data)
		if err != nil {
			return err
		}
		code, err := m.Reset()
		if err != nil {
			return err
		}
		fmt.Printf("New setup code: %s\nRestart the panel to apply it: systemctl restart raspimen\n", code)
		return nil
	case "help", "-h", "--help":
		fs.Usage()
		return nil
	}
	fs.Usage()
	return fmt.Errorf("unknown command %q", command)
}

func serve(addr, data, user string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	a, err := auth.Open(data)
	if err != nil {
		return err
	}
	d := docker.New("/var/run/docker.sock")
	apps, err := store.New(data, d)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())

	metrics := sysinfo.NewCollector("/")
	go metrics.Run(ctx)
	processes := sysinfo.NewProcesses("/")
	background := &jobs.Manager{}
	telegram, err := bot.Open(data, bot.Host{
		Claude:  claude.Client{Docker: d},
		History: metrics.History, Processes: processes.List, Logs: d.Tail, Usage: d.Usage, Updates: updates.List,
		Container: d.Do, Service: services.Do,
		Network: func(ctx context.Context) (network.Status, error) { return network.Get(ctx, port) },
		Upgrade: func(done func(error)) error {
			_, err := background.Start("apt", "apt upgrade", func(ctx context.Context, out io.Writer) error {
				err := updates.Upgrade(ctx, out)
				done(err)
				return err
			})
			return err
		},
		Reboot: func() error {
			if background.Busy() {
				return jobs.ErrBusy
			}
			return services.Power("reboot")
		},
		Read: func(ctx context.Context) bot.Snapshot {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			s := bot.Snapshot{Info: metrics.Info(ctx)}
			if h := metrics.History("live"); len(h) > 0 {
				s.Sample = &h[len(h)-1]
			}
			for _, m := range metrics.History("day") {
				if m.Temp != nil {
					s.MaxTemp = max(s.MaxTemp, *m.Temp)
				}
			}
			s.Containers, s.DockerErr = d.Containers(ctx, false)
			s.Services, _ = services.List(ctx)
			return s
		},
	})
	if err != nil {
		return err
	}
	go telegram.Run(ctx)
	bots, err := chatbots.Open(ctx, data)
	if err != nil {
		return err
	}
	watchers, err := keepers.Open(ctx, data, d)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler: (&server.Server{
			Version: version, Port: port, TerminalUser: user, Auth: a, Metrics: metrics,
			Processes: processes, Docker: d, Store: apps, Projects: projects.Open(data, d), Jobs: background, Bot: telegram, Chatbots: bots, Keepers: watchers, Web: web.Files(), Stop: ctx,
		}).Handler(),
		// Uploads and streams may take hours, so only the headers have a deadline.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	slog.Info("RasPiMen is running", "version", version, "address", listener.Addr().String())
	if a.SetupRequired() {
		slog.Info("open the panel and create a password; get the code with: sudo raspimen setup-code")
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(timeout); err != nil {
		srv.Close()
	}
	background.Wait()
	return nil
}
