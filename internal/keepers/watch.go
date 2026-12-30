package keepers

import (
	"context"
	"log/slog"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

const (
	checkInterval = 30 * time.Second
	goneChecks    = 6 // an update of a Compose project removes the container for a while
	repairsPerDay = 5
	maxPending    = 20
)

type event int

const (
	nothing event = iota
	stopped       // it does not run
	works         // it runs again
	gone          // the container was removed
	failing       // it runs, but keeps reporting errors
)

// watcher turns the state of the container into events. A change counts only when
// two checks in a row agree, so normal restarts stay quiet.
type watcher struct {
	known  event // stopped, works or gone
	last   event
	streak int

	errors  []docker.Line
	quiet   bool      // the current series of errors was already reported
	read    time.Time // the log was read up to here
	started time.Time // last start of the container
}

func (w *watcher) state(c *docker.Container, paused bool) event {
	now := works
	switch {
	case c == nil:
		now = gone
	case !c.Healthy() && !paused:
		now = stopped
	case !c.Healthy():
		w.known, w.last, w.streak = works, works, 0 // stopped on purpose
		return nothing
	}
	if now != w.last {
		w.last, w.streak = now, 0
	}
	w.streak++
	need := 2
	if now == gone {
		need = goneChecks
	}
	if now == w.known || w.streak < need {
		return nothing
	}
	before := w.known
	w.known = now
	if before == nothing && now == works { // the first look
		return nothing
	}
	return now
}

// restarted forgets errors from before a start, so that new ones are reported.
func (w *watcher) restarted(at time.Time) {
	if at.After(w.started) {
		w.started, w.errors, w.quiet = at, nil, false
		if at.After(w.read) {
			w.read = at
		}
	}
}

// log takes the new lines and reports a series of errors once. The next series
// starts after a pause without errors.
func (w *watcher) log(lines []docker.Line, now time.Time) event {
	h := health{errors: w.errors}
	for _, l := range lines {
		h.add(l, now)
	}
	w.errors = h.errors
	for len(w.errors) > 0 && now.Sub(w.errors[0].Time) >= troubleSpan {
		w.errors = w.errors[1:]
	}
	if len(w.errors) == 0 {
		w.quiet = false
	}
	if len(w.errors) >= troubleMin && !w.quiet {
		w.quiet = true
		return failing
	}
	return nothing
}

type outgoing struct {
	chat  int64
	reply telegram.Reply
}

// keeper is one running bot.
type keeper struct {
	m       *Manager
	id      string
	token   string
	pending []outgoing // used only by watch
	repairs []time.Time
}

func (k *keeper) watch(ctx context.Context) {
	w := &watcher{read: time.Now().Add(-troubleSpan)}
	for ctx.Err() == nil {
		if c := k.m.get(k.id); len(c.People) > 0 {
			k.check(ctx, w, c)
			k.flush(ctx)
		}
		telegram.Sleep(ctx, k.m.every)
	}
}

func (k *keeper) check(ctx context.Context, w *watcher, cfg config) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	c, err := find(ctx, k.m.host, cfg.Container)
	if err != nil {
		return // Docker does not answer; the bot of the owner warns about that
	}
	switch w.state(c, cfg.Paused) {
	case stopped:
		if cfg.Auto && k.repair(ctx, c.ID, "start") {
			k.tell(cfg, 0, reply{Title: text(cfg.Lang, "auto_started"), Text: text(cfg.Lang, "auto_started_text"), Buttons: mainButtons(cfg, c, 0)})
			break
		}
		k.tell(cfg, 0, reply{Title: text(cfg.Lang, "warn_stopped"), Text: text(cfg.Lang, "warn_stopped_text"), Buttons: [][]button{{btn(cfg.Lang, "btn_start", "start")}, {btn(cfg.Lang, "btn_home", "home")}}})
	case works:
		k.tell(cfg, 0, reply{Title: text(cfg.Lang, "warn_works"), Buttons: [][]button{{btn(cfg.Lang, "btn_home", "home")}}})
	case gone:
		k.tell(cfg, 0, reply{Title: text(cfg.Lang, "warn_gone"), Text: text(cfg.Lang, "warn_gone_text")})
	}
	if c == nil || c.State != "running" {
		return
	}
	if cfg.Paused && w.streak >= 2 && w.last == works { // somebody started it outside the bot
		k.m.edit(k.id, func(c *config) bool { c.Paused = false; return true })
	}
	started, err := k.m.host.Started(ctx, c.ID)
	if err != nil {
		return
	}
	w.restarted(started)
	lines, err := k.m.host.Since(ctx, c.ID, w.read, dayLines)
	if err != nil {
		return
	}
	if n := len(lines); n > 0 {
		w.read = lines[n-1].Time
	}
	if w.log(lines, time.Now()) != failing {
		return
	}
	last := w.errors[len(w.errors)-1].Text
	why, useful := explain(last)
	out := reply{Title: text(cfg.Lang, "warn_failing"), Text: text(cfg.Lang, why), Buttons: [][]button{{btn(cfg.Lang, "btn_restart", "ask")}, {btn(cfg.Lang, "btn_errors", "errors"), btn(cfg.Lang, "btn_home", "home")}}}
	if cfg.Auto && useful && k.repair(ctx, c.ID, "restart") {
		out.Title, out.Text = text(cfg.Lang, "auto_restarted"), out.Text+"\n\n"+text(cfg.Lang, "auto_restarted_text")
	}
	k.tell(cfg, 0, out)
}

// repair acts without asking, but not endlessly.
func (k *keeper) repair(ctx context.Context, container, action string) bool {
	now := time.Now()
	for len(k.repairs) > 0 && now.Sub(k.repairs[0]) > 24*time.Hour {
		k.repairs = k.repairs[1:]
	}
	if len(k.repairs) >= repairsPerDay {
		return false
	}
	k.repairs = append(k.repairs, now)
	err := k.m.host.Do(ctx, container, action)
	slog.Info("change", "source", "keeper", "action", action, "container", k.m.get(k.id).Container, "error", err)
	return err == nil
}

// tell queues a message for everybody except one person.
func (k *keeper) tell(cfg config, except int64, r reply) {
	for _, p := range cfg.People {
		if p.ID != except {
			k.pending = append(k.pending, outgoing{p.ID, r})
		}
	}
	if extra := len(k.pending) - maxPending; extra > 0 {
		k.pending = k.pending[extra:]
	}
}

// flush keeps what could not be sent for the next round.
func (k *keeper) flush(ctx context.Context) {
	left := k.pending[:0]
	for _, o := range k.pending {
		err := k.m.api.Send(ctx, k.token, o.chat, o.reply)
		if err != nil && !telegram.IsCode(err, 400) && !telegram.IsCode(err, 403) { // those never succeed later
			left = append(left, o)
		}
	}
	k.pending = left
}
