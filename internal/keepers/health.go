package keepers

import (
	"regexp"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
)

const (
	dayLines    = 5000
	troubleSpan = 6 * time.Hour // errors in this time belong to the current trouble
	freshSpan   = 2 * time.Hour // without newer errors the trouble is over
	troubleMin  = 3             // fewer errors are normal for programs that use the network
	sameError   = 10 * time.Second
)

var (
	errorWord = regexp.MustCompile(`(?i)\b(error|xato|ошибка|exception|fatal|panic|traceback|critical|unhandled\w*)\b|\w(Error|Exception)\b`)
	noError   = regexp.MustCompile(`(?i)\b(0|no|without) errors?\b|\berrors?["']?\s*[=:]\s*["']?((0|nil|null|none|false)\b|<nil>|"")`)

	// The first match explains an error.
	reasons = []struct {
		key   string
		words *regexp.Regexp
	}{
		{"why_login", regexp.MustCompile(`(?i)AUTH_KEY|SESSION_(REVOKED|EXPIRED)|USER_DEACTIVATED|not logged in|unauthorized|invalid api key`)},
		{"why_ai", regexp.MustCompile(`(?i)claude|anthropic|openai|usage limit|quota`)},
		{"why_flood", regexp.MustCompile(`(?i)FLOOD|too many requests|rate.?limit`)},
		{"why_disk", regexp.MustCompile(`(?i)ENOSPC|no space left`)},
		{"why_memory", regexp.MustCompile(`(?i)out of memory|heap limit|MemoryError|OOM`)},
		{"why_network", regexp.MustCompile(`(?i)TIMEOUT|timed out|ECONN|ENOTFOUND|EAI_AGAIN|disconnect|connection|network|socket`)},
	}
)

func isError(line string) bool { return errorWord.MatchString(line) && !noError.MatchString(line) }

// explain finds the reason of an error.
func explain(line string) string {
	for _, r := range reasons {
		if r.words.MatchString(line) {
			return r.key
		}
	}
	return "why_unknown"
}

// health is what a log tells about the last 24 hours.
type health struct {
	lines  int
	errors []docker.Line // several lines of one error count once
	last   time.Time
}

func (h *health) add(l docker.Line) {
	h.lines++
	if l.Time.After(h.last) {
		h.last = l.Time
	}
	if isError(l.Text) {
		if n := len(h.errors); n == 0 || l.Time.Sub(h.errors[n-1].Time) > sameError {
			h.errors = append(h.errors, l)
		}
	}
}

func read(lines []docker.Line) health {
	var h health
	for _, l := range lines {
		h.add(l)
	}
	return h
}

// failing reports a program that runs but keeps reporting errors. Those from
// before its last start do not count.
func (h health) failing(now, started time.Time) bool {
	n := 0
	for _, e := range h.errors {
		if now.Sub(e.Time) < troubleSpan && e.Time.After(started) {
			n++
		}
	}
	return n >= troubleMin && now.Sub(h.errors[len(h.errors)-1].Time) < freshSpan
}
