package bot

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
)

const logLines = 40

var colours = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

type button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"` // at most 64 bytes
}

type reply struct {
	text    string
	buttons [][]button
}

// short is enough for Docker to find the container and fits into a button.
func short(id string) string { return id[:min(12, len(id))] }

func actionButtons(lang, id string) []button {
	return []button{{text(lang, "btn_restart"), "ask:" + short(id)}, {text(lang, "btn_logs"), "logs:" + short(id)}}
}

func containerList(lang string, s Snapshot) reply {
	out := reply{text: s.containers(lang)}
	if s.DockerErr != nil {
		return out
	}
	for i, c := range s.Containers {
		if i == 40 { // Telegram allows 100 buttons
			break
		}
		b := button{icon(c) + " " + c.Name, "show:" + short(c.ID)}
		if i%2 == 0 {
			out.buttons = append(out.buttons, []button{b})
		} else {
			out.buttons[len(out.buttons)-1] = append(out.buttons[len(out.buttons)-1], b)
		}
	}
	if len(s.Containers) > 0 {
		out.text += "\n\n" + text(lang, "choose")
	}
	return out
}

// press handles a button. A restart needs a second press to confirm it.
func (b *Bot) press(ctx context.Context, lang, data string) reply {
	action, id, _ := strings.Cut(data, ":")
	back := []button{{text(lang, "btn_back"), "list:"}}
	snap := b.host.Read(ctx)
	if action == "list" {
		return containerList(lang, snap)
	}
	if snap.DockerErr != nil {
		return reply{"🔴 " + text(lang, "no_docker"), [][]button{back}}
	}
	var c *docker.Container
	for i := range snap.Containers {
		if id != "" && short(snap.Containers[i].ID) == id {
			c = &snap.Containers[i]
		}
	}
	if c == nil {
		return reply{text(lang, "gone"), [][]button{back}}
	}
	title := icon(*c) + " " + c.Name
	actions := [][]button{actionButtons(lang, c.ID), back}
	switch action {
	case "show":
		return reply{title + "\n" + c.Status, actions}
	case "ask":
		return reply{title + "\n\n" + text(lang, "sure"), [][]button{{
			{text(lang, "btn_yes"), "restart:" + id}, {text(lang, "btn_no"), "show:" + id},
		}}}
	case "restart":
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		err := b.host.Restart(ctx, c.ID)
		slog.Info("change", "source", "telegram", "action", "restart", "container", c.Name, "error", err)
		if err != nil {
			return reply{"🔴 " + c.Name + "\n" + text(lang, "restart_failed") + "\n" + err.Error(), actions}
		}
		return reply{"✅ " + c.Name + "\n" + text(lang, "restarted"), actions}
	case "logs":
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		lines, err := b.host.Logs(ctx, c.ID, logLines)
		if err != nil {
			return reply{"🔴 " + err.Error(), actions}
		}
		return reply{"📄 " + c.Name + "\n\n" + logText(lang, lines), actions}
	}
	return reply{text(lang, "help"), nil}
}

// logText keeps the end of the log, which matters most.
func logText(lang string, lines []string) string {
	s := strings.TrimSpace(colours.ReplaceAllString(strings.Join(lines, "\n"), ""))
	if s == "" {
		return text(lang, "log_empty")
	}
	if r := []rune(s); len(r) > 3500 {
		s = "…" + string(r[len(r)-3500:])
	}
	return s
}
