// Package gpio reads and sets header pins with Raspberry Pi's pinctrl tool,
// which supports every model including the Pi 5 with its RP1 chip.
package gpio

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/run"
)

var ErrBadPin = errors.New("invalid GPIO pin or setting")

type Pin struct {
	GPIO     int    `json:"gpio"`
	Mode     string `json:"mode"`  // input, output, none or alt
	Level    string `json:"level"` // high, low or ""
	Pull     string `json:"pull"`  // up, down or none
	Function string `json:"function"`
}

type Change struct {
	Mode  string `json:"mode"`
	Level string `json:"level"`
	Pull  string `json:"pull"`
}

var line = regexp.MustCompile(`^\s*(\d+):\s+(\S+)\s+(?:(?:dh|dl|--)\s+)?(\S+)\s+\|\s+(\S+)\s+//\s+(\S+)\s+=\s+(.*)$`)

func List(ctx context.Context) ([]Pin, error) {
	out, err := run.Output(ctx, 3*time.Second, "pinctrl", "get", "0-27")
	if err != nil {
		return nil, err
	}
	return parse(out), nil
}

func parse(out string) []Pin {
	pins := []Pin{}
	for l := range strings.Lines(out) {
		m := line.FindStringSubmatch(strings.TrimRight(l, "\n"))
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		p := Pin{GPIO: n, Function: strings.TrimSpace(m[6]), Mode: "alt"}
		switch m[2] {
		case "ip":
			p.Mode = "input"
		case "op":
			p.Mode = "output"
		case "no":
			p.Mode = "none"
		}
		p.Level = map[string]string{"hi": "high", "lo": "low"}[m[4]]
		p.Pull = map[string]string{"pu": "up", "pd": "down"}[m[3]]
		if p.Pull == "" {
			p.Pull = "none"
		}
		pins = append(pins, p)
	}
	return pins
}

func (c Change) args(pin int) ([]string, error) {
	if pin < 0 || pin > 27 {
		return nil, ErrBadPin
	}
	args := []string{"set", strconv.Itoa(pin)}
	switch c.Mode {
	case "output":
		// The level goes in the same call, so the pin never glitches.
		level := map[string]string{"high": "dh", "low": "dl"}[c.Level]
		if level == "" {
			return nil, ErrBadPin
		}
		return append(args, "op", level), nil
	case "input":
		pull := map[string]string{"up": "pu", "down": "pd", "none": "pn"}[c.Pull]
		if pull == "" {
			return nil, ErrBadPin
		}
		return append(args, "ip", pull), nil
	}
	return nil, ErrBadPin
}

func Set(ctx context.Context, pin int, c Change) error {
	args, err := c.args(pin)
	if err != nil {
		return err
	}
	_, err = run.Output(ctx, 3*time.Second, "pinctrl", args...)
	return err
}
