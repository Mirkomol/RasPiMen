package keepers

import (
	"regexp"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
)

const (
	dayLines    = 5000
	troubleSpan = 6 * time.Hour // errors in this time belong to the current trouble
	freshSpan   = 2 * time.Hour // without newer errors the trouble is over
	troubleMin  = 3             // fewer errors are normal for programs that use the network
	sameError   = 10 * time.Second
	blocks      = 12 // of two hours each
)

var (
	errorWord = regexp.MustCompile(`(?i)\b(error|xato|ошибка|exception|fatal|panic|traceback|critical|unhandled\w*)\b|\w(Error|Exception)\b`)
	noError   = regexp.MustCompile(`(?i)\b(0|no|without) errors?\b|\berrors?["']?\s*[=:]\s*["']?((0|nil|null|none|false)\b|<nil>|"")`)

	// The first match explains an error. Only connection and memory problems, and
	// unknown ones, are worth a restart.
	reasons = []struct {
		key     string
		restart bool
		words   *regexp.Regexp
	}{
		{"why_login", false, regexp.MustCompile(`(?i)AUTH_KEY|SESSION_(REVOKED|EXPIRED)|USER_DEACTIVATED|not logged in|unauthorized|invalid api key`)},
		{"why_ai", false, regexp.MustCompile(`(?i)claude|anthropic|openai|usage limit|quota`)},
		{"why_flood", false, regexp.MustCompile(`(?i)FLOOD|too many requests|rate.?limit`)},
		{"why_disk", false, regexp.MustCompile(`(?i)ENOSPC|no space left`)},
		{"why_memory", true, regexp.MustCompile(`(?i)out of memory|heap limit|MemoryError|OOM`)},
		{"why_network", true, regexp.MustCompile(`(?i)TIMEOUT|timed out|ECONN|ENOTFOUND|EAI_AGAIN|disconnect|connection|network|socket`)},
	}
)

func isError(line string) bool { return errorWord.MatchString(line) && !noError.MatchString(line) }

// explain finds the reason of an error; restart tells whether a restart can help.
func explain(line string) (key string, restart bool) {
	for _, r := range reasons {
		if r.words.MatchString(line) {
			return r.key, r.restart
		}
	}
	return "why_unknown", true
}

// health is what a log tells about the last 24 hours.
type health struct {
	strip  [blocks]int // 0 silent, 1 active, 2 with errors; the last one is now
	lines  int
	errors []docker.Line // several lines of one error count once
	last   time.Time
}

func (h *health) add(l docker.Line, now time.Time) {
	block := blocks - 1 - int(now.Sub(l.Time)/(24*time.Hour/blocks))
	h.lines++
	if l.Time.After(h.last) {
		h.last = l.Time
	}
	state := 1
	if isError(l.Text) {
		state = 2
		if n := len(h.errors); n == 0 || l.Time.Sub(h.errors[n-1].Time) > sameError {
			h.errors = append(h.errors, l)
		}
	}
	if block >= 0 && block < blocks {
		h.strip[block] = max(h.strip[block], state)
	}
}

func read(lines []docker.Line, now time.Time) health {
	var h health
	for _, l := range lines {
		h.add(l, now)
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

func (h health) picture() string {
	var out strings.Builder
	for _, b := range h.strip {
		out.WriteString([3]string{"⬜️", "🟩", "🟥"}[b])
	}
	return out.String()
}
