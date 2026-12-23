// Package updates manages Debian packages with apt.
package updates

import (
	"context"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/run"
)

type Package struct {
	Name     string `json:"name"`
	Current  string `json:"current"`
	New      string `json:"new"`
	Security bool   `json:"security"`
}

type Status struct {
	Checked  int64     `json:"checked"` // when package lists were refreshed
	Packages []Package `json:"packages"`
}

var row = regexp.MustCompile(`^([^/\s]+)/(\S+) (\S+) \S+ \[upgradable from: ([^\]]+)\]`)

func List(ctx context.Context) (Status, error) {
	st := Status{Packages: []Package{}}
	out, err := run.Output(ctx, 30*time.Second, "apt", "list", "--upgradable")
	if err != nil {
		return st, err
	}
	st.Packages = parse(out)
	for _, p := range []string{"/var/lib/apt/periodic/update-success-stamp", "/var/lib/apt/lists"} {
		if info, err := os.Stat(p); err == nil {
			st.Checked = max(st.Checked, info.ModTime().UnixMilli())
		}
	}
	return st, nil
}

func parse(out string) []Package {
	list := []Package{}
	for l := range strings.Lines(out) {
		if m := row.FindStringSubmatch(l); m != nil {
			list = append(list, Package{m[1], m[4], m[3], strings.Contains(m[2], "security")})
		}
	}
	return list
}

func Refresh(ctx context.Context, out io.Writer) error {
	return apt(ctx, out, "update")
}

// Upgrade keeps existing configuration files when a package ships a new one.
// It may add packages, as kernel updates do, but never removes any.
func Upgrade(ctx context.Context, out io.Writer) error {
	if err := Refresh(ctx, out); err != nil {
		return err
	}
	return apt(ctx, out, "upgrade", "--with-new-pkgs", "-y",
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold")
}

func apt(ctx context.Context, out io.Writer, args ...string) error {
	cmd := run.Command(ctx, "apt-get", append([]string{"-o", "DPkg::Lock::Timeout=60", "-q"}, args...)...)
	cmd.Env = append(cmd.Env, "DEBIAN_FRONTEND=noninteractive")
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}
