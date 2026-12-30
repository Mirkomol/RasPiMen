// Package services controls systemd services through systemctl.
package services

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/run"
)

const (
	self       = "raspimen.service"
	powerDelay = 2 * time.Second
)

var (
	ErrBadUnit   = errors.New("invalid service name")
	ErrBadAction = errors.New("invalid service action")
	ErrSelf      = errors.New("RasPiMen cannot stop itself")

	unitName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9:_.@\\-]*\.service$`)
	actions  = map[string]bool{"start": true, "stop": true, "restart": true, "enable": true, "disable": true}
	// Stopping one of these can cut off remote access to the Pi.
	critical = map[string]bool{
		"ssh.service": true, "sshd.service": true, "NetworkManager.service": true, "tailscaled.service": true,
		"dbus.service": true, "systemd-logind.service": true, "systemd-journald.service": true,
		"systemd-udevd.service": true, "wpa_supplicant.service": true, "docker.service": true, "containerd.service": true,
	}
)

type Service struct {
	Unit        string `json:"unit"`
	Description string `json:"description"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Startup     string `json:"startup"` // enabled, disabled, static, masked ...
	Critical    bool   `json:"critical"`
}

func List(ctx context.Context) ([]Service, error) {
	units, err := run.Output(ctx, 10*time.Second, "systemctl", "list-units", "--type=service", "--all", "--output=json", "--no-pager")
	if err != nil {
		return nil, err
	}
	files, err := run.Output(ctx, 10*time.Second, "systemctl", "list-unit-files", "--type=service", "--output=json", "--no-pager")
	if err != nil {
		return nil, err
	}
	return merge(units, files)
}

func merge(unitsJSON, filesJSON string) ([]Service, error) {
	var units []struct{ Unit, Load, Active, Sub, Description string }
	var files []struct {
		UnitFile string `json:"unit_file"`
		State    string
	}
	if err := json.Unmarshal([]byte(unitsJSON), &units); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(filesJSON), &files); err != nil {
		return nil, err
	}
	startup := map[string]string{}
	for _, f := range files {
		startup[f.UnitFile] = f.State
	}
	out := []Service{}
	loaded := map[string]bool{}
	for _, u := range units {
		if u.Load == "not-found" {
			continue
		}
		loaded[u.Unit] = true
		state := startup[u.Unit]
		if at := strings.IndexByte(u.Unit, '@'); state == "" && at > 0 {
			state = startup[u.Unit[:at+1]+".service"]
		}
		out = append(out, Service{u.Unit, u.Description, u.Active, u.Sub, state, critical[u.Unit]})
	}
	for _, f := range files {
		// Templates (name@.service) cannot be started without an instance name.
		if loaded[f.UnitFile] || strings.Contains(f.UnitFile, "@.") || f.State == "alias" {
			continue
		}
		out = append(out, Service{f.UnitFile, "", "inactive", "dead", f.State, critical[f.UnitFile]})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Unit) < strings.ToLower(out[j].Unit) })
	return out, nil
}

func validate(unit, action string) error {
	switch {
	case !unitName.MatchString(unit):
		return ErrBadUnit
	case !actions[action]:
		return ErrBadAction
	case unit == self && action != "enable":
		return ErrSelf
	}
	return nil
}

func Do(ctx context.Context, unit, action string) error {
	if err := validate(unit, action); err != nil {
		return err
	}
	_, err := run.Output(ctx, 60*time.Second, "systemctl", "--no-ask-password", action, "--", unit)
	return err
}

// Power restarts or switches off the machine after a short delay, which lets the
// answer to the request leave first.
func Power(action string) error {
	if action != "reboot" && action != "poweroff" {
		return ErrBadAction
	}
	time.AfterFunc(powerDelay, func() {
		if _, err := run.Output(context.Background(), 20*time.Second, "systemctl", action); err != nil {
			slog.Error("power action failed", "action", action, "error", err)
		}
	})
	return nil
}

// Logs follows the journal of a unit.
func Logs(ctx context.Context, unit string, emit func(string) error) error {
	if !unitName.MatchString(unit) {
		return ErrBadUnit
	}
	return run.Lines(ctx, emit, "journalctl", "--unit="+unit, "--lines=300", "--follow", "--output=short-iso", "--no-pager")
}
