package bot

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
)

const (
	defaultReport = "08:00"
	noReport      = "off"
	reportWindow  = 3 * time.Hour // a Pi that was off at the set time still reports
)

var ErrBadTime = errors.New("the time must look like 08:00")

// SetReport changes the time of the daily report; "off" stops it.
func (b *Bot) SetReport(at string) error {
	if _, err := time.Parse("15:04", at); at != noReport && (err != nil || len(at) != 5) {
		return ErrBadTime
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.cfg
	c.Report, c.Reported = at, ""
	return b.save(c)
}

func reportTime(c config) string {
	if c.Report == "" {
		return defaultReport
	}
	return c.Report
}

func reportDue(now time.Time, at, last string) bool {
	t, err := time.Parse("15:04", at)
	if err != nil || last == now.Format(time.DateOnly) {
		return false
	}
	due := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
	return !now.Before(due) && now.Sub(due) < reportWindow
}

// takeReport reports whether it is time and remembers that today is done.
func (b *Bot) takeReport(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.cfg
	if !reportDue(now, reportTime(c), c.Reported) {
		return false
	}
	c.Reported = now.Format(time.DateOnly)
	if err := b.save(c); err != nil {
		slog.Error("telegram: cannot save the report date", "error", err)
		return false // otherwise the report would repeat every 30 seconds
	}
	return true
}

// bad lists everything that needs attention.
func (s Snapshot) bad(lang string) []string {
	var out []string
	for _, p := range newWatcher().problems(s, lang) {
		out = append(out, p.warning)
	}
	sort.Strings(out)
	if s.Info.RebootRequired {
		out = append(out, text(lang, "reboot_needed"))
	}
	return out
}

func (s Snapshot) report(lang string) string {
	out := s.status(lang)
	if s.MaxTemp > 0 {
		out += "\n" + fmt.Sprintf(text(lang, "max_temp"), s.MaxTemp)
	}
	bad := s.bad(lang)
	if len(bad) == 0 {
		return out + "\n\n" + text(lang, "fine")
	}
	return out + "\n\n" + strings.Join(bad, "\n")
}
