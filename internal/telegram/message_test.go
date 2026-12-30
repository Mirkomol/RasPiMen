package telegram

import (
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestRenderMarksTheRightParts(t *testing.T) {
	r := Reply{Title: "🖥 raspi", Text: "a <b> & c", Log: "\x1b[31mboom 🔴\x1b[0m\n"}
	text, marks := r.render()
	if text != "🖥 raspi\na <b> & c\n\nboom 🔴" || len(marks) != 2 {
		t.Fatalf("%q %v", text, marks)
	}
	all := utf16.Encode([]rune(text))
	for i, want := range []string{"🖥 raspi", "boom 🔴"} {
		m := marks[i]
		if got := string(utf16.Decode(all[m.Offset : m.Offset+m.Length])); got != want {
			t.Errorf("%s: %q", m.Type, got)
		}
	}
}

func TestLongMessagesFit(t *testing.T) {
	long := strings.Repeat("ö", 9000)
	for _, r := range []Reply{{Title: "t", Text: long}, {Title: "t", Text: long, Log: long + "end"}} {
		text, _ := r.render()
		if n := units(text); n > 4096 {
			t.Errorf("%d characters", n)
		}
		if r.Log != "" && !strings.HasSuffix(text, "end") {
			t.Error("the end of the log must stay")
		}
	}
}

func TestSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{50 * time.Hour: "2 kun 2 soat", 61 * time.Minute: "1 soat 1 daqiqa", time.Second: "0 daqiqa"} {
		if got := Span("uz", d); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
}
