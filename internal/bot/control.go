package bot

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const (
	logLines    = 40
	confirmTime = 2 * time.Minute // a forgotten "Yes" button must not restart the Pi days later
)

type (
	button = telegram.Button
	reply  = telegram.Reply
)

func btn(lang, key, data string) button { return button{Text: text(lang, key), Data: data} }

// short is enough for Docker to find the container and fits into a button.
func short(id string) string { return id[:min(12, len(id))] }

// commands are what can be written or chosen from the keys below the text field.
var commands = []struct{ command, key, page string }{
	{"status", "cmd_status", "home"},
	{"chart", "cmd_chart", "chart:hour"},
	{"docker", "cmd_docker", "list"},
	{"services", "cmd_services", "services"},
	{"claude", "cmd_claude", "claude"},
	{"settings", "cmd_settings", "settings"},
}

func keyboard(lang string) [][]string {
	return [][]string{{text(lang, "cmd_status"), text(lang, "cmd_chart")}, {text(lang, "cmd_docker"), text(lang, "cmd_services")}, {text(lang, "cmd_claude")}}
}

func home(lang string, s Snapshot) reply {
	r := reply{Title: "🖥 " + s.Info.Hostname, Text: s.status(lang)}
	if bad := s.bad(lang); len(bad) > 0 {
		r.Text += "\n\n" + strings.Join(bad, "\n")
	} else {
		r.Text += "\n\n" + text(lang, "fine")
	}
	r.Buttons = [][]button{
		{btn(lang, "btn_refresh", "home"), btn(lang, "cmd_chart", "chart:hour")},
		{btn(lang, "cmd_docker", "list"), btn(lang, "cmd_services", "services")},
		{btn(lang, "btn_top", "top"), btn(lang, "btn_disk", "disk")},
		{btn(lang, "btn_net", "net"), btn(lang, "btn_updates", "updates")},
		{btn(lang, "cmd_claude", "claude")},
		{btn(lang, "cmd_settings", "settings"), btn(lang, "btn_reboot", "reboot")},
	}
	return r
}

func footer(lang, page string) []button {
	return []button{btn(lang, "btn_refresh", page), btn(lang, "btn_home", "home")}
}

func containerList(lang string, s Snapshot) reply {
	out := reply{Title: text(lang, "cmd_docker"), Text: s.containers(lang)}
	if s.DockerErr == nil {
		for i, c := range s.Containers {
			if i == 40 { // Telegram allows 100 buttons
				break
			}
			b := button{Text: icon(c) + " " + c.Name, Data: "show:" + short(c.ID)}
			if i%2 == 0 {
				out.Buttons = append(out.Buttons, []button{b})
			} else {
				out.Buttons[len(out.Buttons)-1] = append(out.Buttons[len(out.Buttons)-1], b)
			}
		}
	}
	if len(out.Buttons) > 0 {
		out.Text += "\n\n" + text(lang, "choose")
	}
	out.Buttons = append(out.Buttons, footer(lang, "list"))
	return out
}

func containerButtons(lang string, c docker.Container) [][]button {
	id := short(c.ID)
	if c.State != "running" && c.State != "restarting" {
		return [][]button{{btn(lang, "btn_start", "start:"+id), btn(lang, "btn_logs", "logs:"+id)}, {btn(lang, "btn_back", "list")}}
	}
	return [][]button{
		{btn(lang, "btn_restart", "ask:"+id), btn(lang, "btn_stop", "askstop:"+id)},
		{btn(lang, "btn_logs", "logs:"+id), btn(lang, "btn_refresh", "show:"+id)},
		{btn(lang, "btn_back", "list")},
	}
}

// press handles a button or a command. Everything that interrupts something
// needs a second press to confirm it.
func (b *Bot) press(ctx context.Context, lang, data string) reply {
	action, id, _ := strings.Cut(data, ":")
	switch action {
	case "home":
		return home(lang, b.host.Read(ctx))
	case "list":
		return containerList(lang, b.host.Read(ctx))
	case "show", "ask", "askstop", "restart", "stop", "start", "logs":
		return b.container(ctx, lang, action, id)
	case "services", "svc", "svcdo":
		return b.service(ctx, lang, action, id)
	case "claude":
		return b.claudePage(ctx, lang)
	case "cllogin":
		return b.startSignIn(ctx, lang, id)
	case "clcancel":
		b.stopSignIn()
		return b.claudePage(ctx, lang)
	case "top":
		return top(lang, b.host.Processes())
	case "disk":
		return reply{Title: text(lang, "btn_disk"), Text: b.host.Read(ctx).disks(lang), Buttons: [][]button{footer(lang, "disk")}}
	case "net":
		return b.network(ctx, lang)
	case "updates", "upgrade":
		return b.updates(ctx, lang, action, id)
	case "reboot":
		return b.reboot(lang, id)
	case "settings", "report", "mute", "lang":
		return b.settings(lang, action, id)
	}
	return reply{Text: text(lang, "help"), Buttons: [][]button{{btn(lang, "btn_home", "home")}}}
}

func (b *Bot) container(ctx context.Context, lang, action, id string) reply {
	back := [][]button{{btn(lang, "btn_back", "list")}}
	snap := b.host.Read(ctx)
	if snap.DockerErr != nil {
		return reply{Text: "🔴 " + text(lang, "no_docker"), Buttons: back}
	}
	find := func() *docker.Container {
		for i := range snap.Containers {
			if id != "" && short(snap.Containers[i].ID) == id {
				return &snap.Containers[i]
			}
		}
		return nil
	}
	c := find()
	if c == nil {
		return reply{Text: text(lang, "gone"), Buttons: back}
	}
	note := ""
	switch action {
	case "ask", "askstop":
		question, yes := "sure", "restart:"
		if action == "askstop" {
			question, yes = "sure_stop", "stop:"
		}
		return reply{Title: icon(*c) + " " + c.Name, Text: text(lang, question), Buttons: [][]button{{btn(lang, "btn_yes", yes+id), btn(lang, "btn_no", "show:"+id)}}}
	case "logs":
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		lines, err := b.host.Logs(ctx, c.ID, logLines)
		if err != nil {
			return reply{Text: "🔴 " + err.Error(), Buttons: containerButtons(lang, *c)}
		}
		log := telegram.CleanLog(strings.Join(lines, "\n"))
		if log == "" {
			return reply{Title: "📄 " + c.Name, Text: text(lang, "log_empty"), Buttons: containerButtons(lang, *c)}
		}
		return reply{Title: "📄 " + c.Name, Log: log, Buttons: containerButtons(lang, *c)}
	case "restart", "stop", "start":
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		err := b.host.Container(ctx, c.ID, action)
		slog.Info("change", "source", "telegram", "action", action, "container", c.Name, "error", err)
		if err != nil {
			note = text(lang, "failed_action") + "\n" + err.Error() + "\n\n"
		} else {
			note = text(lang, "done_"+action) + "\n\n"
		}
		snap = b.host.Read(ctx)
		if after := find(); after != nil {
			c = after
		}
	}
	out := note + c.Status
	if c.State == "running" && b.host.Usage != nil {
		cpu, mem := b.host.Usage(ctx, c.ID)
		out += "\n" + fmt.Sprintf(text(lang, "usage"), cpu)
		if mem > 0 { // Raspberry Pi OS does not measure it by default
			out += " · " + fmt.Sprintf(text(lang, "usage_memory"), float64(mem)/(1<<20))
		}
	}
	if !strings.HasPrefix(c.Image, "sha256:") { // the name is gone after a rebuild
		out += "\n" + c.Image
	}
	return reply{Title: icon(*c) + " " + c.Name, Text: out, Buttons: containerButtons(lang, *c)}
}

// service lists the failed services and restarts one of them.
func (b *Bot) service(ctx context.Context, lang, action, unit string) reply {
	snap := b.host.Read(ctx)
	failed := snap.failed()
	page := reply{Title: text(lang, "cmd_services"), Text: snap.services(lang)}
	known := false
	for _, name := range failed {
		known = known || name == unit
	}
	switch {
	case action == "svc" && known:
		return reply{Title: "🔴 " + unit, Text: text(lang, "sure_service"), Buttons: [][]button{{btn(lang, "btn_yes", "svcdo:"+unit), btn(lang, "btn_no", "services")}}}
	case action == "svcdo" && known:
		err := b.host.Service(ctx, unit+".service", "restart")
		slog.Info("change", "source", "telegram", "action", "restart", "service", unit, "error", err)
		if err != nil {
			page.Text = text(lang, "failed_action") + "\n" + err.Error()
		} else {
			page.Text = "✅ " + unit + "\n" + text(lang, "done_restart")
			failed = nil
		}
	}
	for _, name := range failed[:min(10, len(failed))] {
		if len(name) <= 50 { // a button carries at most 64 bytes
			page.Buttons = append(page.Buttons, []button{{Text: "🔄 " + name, Data: "svc:" + name}})
		}
	}
	page.Buttons = append(page.Buttons, footer(lang, "services"))
	return page
}

func top(lang string, list []sysinfo.Process) reply {
	const rows = 5
	row := func(value string, p sysinfo.Process) string { return value + "  " + p.Name }
	out := []string{text(lang, "top_cpu")}
	sort.Slice(list, func(i, j int) bool { return list[i].CPU > list[j].CPU })
	for _, p := range list[:min(rows, len(list))] {
		out = append(out, row(fmt.Sprintf("%.0f%%", p.CPU), p))
	}
	out = append(out, "", text(lang, "top_memory"))
	sort.Slice(list, func(i, j int) bool { return list[i].Memory > list[j].Memory })
	for _, p := range list[:min(rows, len(list))] {
		out = append(out, row(fmt.Sprintf("%.0f MB", float64(p.Memory)/(1<<20)), p))
	}
	return reply{Title: text(lang, "btn_top"), Text: strings.Join(out, "\n"), Buttons: [][]button{footer(lang, "top")}}
}

func (b *Bot) network(ctx context.Context, lang string) reply {
	page := reply{Title: text(lang, "btn_net"), Buttons: [][]button{footer(lang, "net")}}
	st, err := b.host.Network(ctx)
	if err != nil {
		page.Text = "🔴 " + err.Error()
		return page
	}
	var out []string
	for _, i := range st.Interfaces {
		if i.Physical && i.Up && len(i.IPs) > 0 {
			name := text(lang, "net_cable")
			if i.Wifi {
				name = "Wi-Fi"
			}
			out = append(out, "🟢 "+name+": "+i.IPs[0])
		}
	}
	switch ts := st.Tailscale; {
	case !ts.Installed:
	case ts.State == "Running" && len(ts.IPs) > 0:
		out = append(out, "🟢 Tailscale: "+ts.IPs[0])
	default:
		out = append(out, "🔴 "+text(lang, "net_no_tailscale"))
	}
	if s := b.host.Read(ctx).Sample; s != nil {
		out = append(out, "", fmt.Sprintf(text(lang, "net_speed"), speed(s.NetRx), speed(s.NetTx)))
	}
	page.Text = strings.Join(out, "\n")
	return page
}

func speed(bytes float64) string {
	if bytes >= 1<<20 {
		return fmt.Sprintf("%.1f MB/s", bytes/(1<<20))
	}
	return fmt.Sprintf("%.0f KB/s", bytes/(1<<10))
}

// confirmed checks the time in a "Yes" button.
func confirmed(stamp string, now time.Time) bool {
	sec, err := strconv.ParseInt(stamp, 10, 64)
	age := now.Sub(time.Unix(sec, 0))
	return err == nil && age >= 0 && age < confirmTime
}

func stamp() string { return strconv.FormatInt(time.Now().Unix(), 10) }

func (b *Bot) updates(ctx context.Context, lang, action, when string) reply {
	page := reply{Title: text(lang, "btn_updates"), Buttons: [][]button{footer(lang, "updates")}}
	if action == "upgrade" {
		if !confirmed(when, time.Now()) {
			page.Text = text(lang, "expired")
			return page
		}
		// The result comes later as a message of its own.
		err := b.host.Upgrade(func(err error) {
			done := reply{Text: text(lang, "upgrade_done"), Buttons: [][]button{footer(lang, "updates")}}
			if err != nil {
				done.Text = "🔴 " + text(lang, "upgrade_failed") + "\n" + err.Error()
			}
			b.say(done)
		})
		slog.Info("change", "source", "telegram", "action", "upgrade", "error", err)
		if err != nil {
			page.Text = text(lang, "busy")
			return page
		}
		page.Text = text(lang, "upgrade_started")
		return page
	}
	st, err := b.host.Updates(ctx)
	if err != nil {
		page.Text = "🔴 " + err.Error()
		return page
	}
	if len(st.Packages) == 0 {
		page.Text = text(lang, "no_updates")
	} else {
		security, names := 0, []string{}
		for i, p := range st.Packages {
			if p.Security {
				security++
			}
			if i < 15 {
				names = append(names, "• "+p.Name)
			}
		}
		if extra := len(st.Packages) - len(names); extra > 0 {
			names = append(names, fmt.Sprintf(text(lang, "more"), extra))
		}
		page.Text = fmt.Sprintf(text(lang, "updates_ready"), len(st.Packages), security) + "\n\n" + strings.Join(names, "\n") + "\n\n" + text(lang, "sure_upgrade")
		page.Buttons = [][]button{{btn(lang, "btn_upgrade", "upgrade:"+stamp())}, page.Buttons[0]}
	}
	if st.Checked > 0 {
		page.Text += "\n\n" + fmt.Sprintf(text(lang, "checked"), telegram.Span(lang, time.Since(time.UnixMilli(st.Checked))))
	}
	return page
}

// reboot asks first. Telegram may deliver a press again if the Pi goes down too
// early, so each confirmation is remembered and works only once.
func (b *Bot) reboot(lang, when string) reply {
	page := reply{Title: text(lang, "btn_reboot"), Buttons: [][]button{{btn(lang, "btn_home", "home")}}}
	if when == "" {
		page.Text = text(lang, "sure_reboot")
		page.Buttons = [][]button{{btn(lang, "btn_yes", "reboot:"+stamp()), btn(lang, "btn_no", "home")}}
		return page
	}
	if !confirmed(when, time.Now()) || !b.useOnce(when) {
		page.Text = text(lang, "expired")
		return page
	}
	err := b.host.Reboot()
	slog.Info("change", "source", "telegram", "action", "reboot", "error", err)
	if err != nil {
		page.Text = text(lang, "busy")
		return page
	}
	page.Text, page.Buttons = text(lang, "rebooting"), nil
	return page
}

func (b *Bot) useOnce(when string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.cfg
	if c.Rebooted == when {
		return false
	}
	c.Rebooted = when
	return b.save(c) == nil
}

func (b *Bot) settings(lang, action, value string) reply {
	page := reply{}
	switch action {
	case "report":
		if err := b.SetReport(value); err != nil {
			page.Text = "🔴 " + err.Error() + "\n\n"
		}
	case "mute":
		if hours, err := strconv.Atoi(value); err == nil && hours >= 0 && hours <= 24 {
			b.change(func(c *config) {
				c.Muted = 0
				if hours > 0 {
					c.Muted = time.Now().Add(time.Duration(hours) * time.Hour).Unix()
				}
			})
		}
	case "lang":
		if value == "uz" || value == "en" {
			b.change(func(c *config) { c.Lang = value })
			lang = value
		}
	}
	cfg := b.current()
	page.Title = text(lang, "cmd_settings")
	at := reportTime(cfg)
	if at == noReport {
		page.Text += text(lang, "report_off")
	} else {
		page.Text += fmt.Sprintf(text(lang, "report_at"), at)
	}
	if left := time.Until(time.Unix(cfg.Muted, 0)); left > 0 {
		page.Text += "\n" + fmt.Sprintf(text(lang, "muted"), telegram.Span(lang, left+time.Minute))
	} else {
		page.Text += "\n" + text(lang, "unmuted")
	}
	page.Text += "\n\n" + text(lang, "settings_help")
	times := []button{}
	for _, t := range []string{"07:00", "08:00", "09:00", "20:00"} {
		times = append(times, button{Text: "☀️ " + t, Data: "report:" + t})
	}
	page.Buttons = [][]button{
		times[:2], times[2:], {btn(lang, "btn_report_off", "report:"+noReport)},
		{btn(lang, "btn_mute_1", "mute:1"), btn(lang, "btn_mute_8", "mute:8")}, {btn(lang, "btn_unmute", "mute:0")},
		{{Text: "🇺🇿 Özbekcha", Data: "lang:uz"}, {Text: "🇬🇧 English", Data: "lang:en"}}, {btn(lang, "btn_home", "home")},
	}
	return page
}
