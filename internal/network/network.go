// Package network reports interfaces and manages Wi-Fi and Tailscale access.
package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/run"
)

var (
	ErrBadSSID   = errors.New("invalid Wi-Fi name or password")
	ErrServeUsed = errors.New("tailscale serve is already used by another service on this Pi")
)

type Interface struct {
	Name     string   `json:"name"`
	MAC      string   `json:"mac"`
	Up       bool     `json:"up"`
	Physical bool     `json:"physical"`
	Wifi     bool     `json:"wifi"`
	IPs      []string `json:"ips"`
}

type Tailscale struct {
	Installed bool     `json:"installed"`
	State     string   `json:"state"`
	DNSName   string   `json:"dnsName"`
	IPs       []string `json:"ips"`
	HTTPS     bool     `json:"https"` // the panel is published inside the tailnet
}

type Status struct {
	Hostname   string      `json:"hostname"`
	Interfaces []Interface `json:"interfaces"`
	Tailscale  Tailscale   `json:"tailscale"`
}

func Get(ctx context.Context, port string) (Status, error) {
	host, _ := os.Hostname()
	st := Status{Hostname: host, Interfaces: []Interface{}, Tailscale: tailscale(ctx, port)}
	list, err := net.Interfaces()
	if err != nil {
		return st, err
	}
	for _, i := range list {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		sys := "/sys/class/net/" + i.Name
		out := Interface{
			Name: i.Name, MAC: i.HardwareAddr.String(), Up: i.Flags&net.FlagRunning != 0,
			Physical: exists(sys + "/device"), Wifi: exists(sys + "/wireless"), IPs: []string{},
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLinkLocalUnicast() {
				out.IPs = append(out.IPs, n.IP.String())
			}
		}
		st.Interfaces = append(st.Interfaces, out)
	}
	sort.SliceStable(st.Interfaces, func(i, j int) bool { return st.Interfaces[i].Physical && !st.Interfaces[j].Physical })
	return st, nil
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func tailscale(ctx context.Context, port string) Tailscale {
	ts := Tailscale{IPs: []string{}}
	out, err := run.Output(ctx, 4*time.Second, "tailscale", "status", "--json", "--peers=false")
	if err != nil {
		ts.Installed = !errors.Is(err, run.ErrNotInstalled)
		return ts
	}
	var raw struct {
		BackendState string
		Self         struct {
			DNSName      string
			TailscaleIPs []string
		}
	}
	ts.Installed = true
	if json.Unmarshal([]byte(out), &raw) == nil {
		ts.State = raw.BackendState
		ts.DNSName = strings.TrimSuffix(raw.Self.DNSName, ".")
		if raw.Self.TailscaleIPs != nil {
			ts.IPs = raw.Self.TailscaleIPs
		}
	}
	if serve, err := run.Output(ctx, 4*time.Second, "tailscale", "serve", "status", "--json"); err == nil {
		ts.HTTPS, _ = serveState(serve, port)
	}
	return ts
}

// serveState tells whether the serve config points at the panel, and whether it
// contains anything that belongs to someone else.
func serveState(out, port string) (ours, foreign bool) {
	var cfg struct {
		TCP map[string]json.RawMessage
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
	}
	if json.Unmarshal([]byte(out), &cfg) != nil {
		return false, false
	}
	for host, web := range cfg.Web {
		if !strings.HasSuffix(host, ":443") {
			continue
		}
		for path, h := range web.Handlers {
			if path == "/" && h.Proxy == "http://127.0.0.1:"+port {
				ours = true
			} else {
				foreign = true
			}
		}
	}
	if _, used := cfg.TCP["443"]; used && !ours {
		foreign = true
	}
	return ours, foreign
}

// SetHTTPS publishes the panel at https://<machine>.<tailnet>.ts.net. It stays
// private to the tailnet and gets a valid certificate.
func SetHTTPS(ctx context.Context, port string, on bool) error {
	cur, err := run.Output(ctx, 4*time.Second, "tailscale", "serve", "status", "--json")
	if err != nil {
		return err
	}
	ours, foreign := serveState(cur, port)
	if foreign {
		return ErrServeUsed
	}
	if on == ours {
		return nil
	}
	args := []string{"serve", "--https=443", "off"}
	if on {
		args = []string{"serve", "--bg", "--https=443", "http://127.0.0.1:" + port}
	}
	_, err = run.Output(ctx, 20*time.Second, "tailscale", args...)
	return err
}

type Wifi struct {
	SSID     string `json:"ssid"`
	Signal   int    `json:"signal"`
	Security string `json:"security"`
	Active   bool   `json:"active"`
}

func ScanWifi(ctx context.Context) ([]Wifi, error) {
	out, err := run.Output(ctx, 25*time.Second, "nmcli", "-t", "-f", "IN-USE,SIGNAL,SECURITY,SSID", "device", "wifi", "list", "--rescan", "auto")
	if err != nil {
		return nil, err
	}
	return parseWifi(out), nil
}

func parseWifi(out string) []Wifi {
	best := map[string]Wifi{}
	for l := range strings.Lines(out) {
		f := splitTerse(strings.TrimRight(l, "\n"))
		if len(f) != 4 || f[3] == "" {
			continue
		}
		sig, _ := strconv.Atoi(f[1])
		w := Wifi{SSID: f[3], Signal: sig, Security: f[2], Active: f[0] == "*"}
		if old, ok := best[w.SSID]; ok { // several access points share one name
			w.Active = w.Active || old.Active
			w.Signal = max(w.Signal, old.Signal)
		}
		best[w.SSID] = w
	}
	list := []Wifi{}
	for _, w := range best {
		list = append(list, w)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Active != list[j].Active {
			return list[i].Active
		}
		if list[i].Signal != list[j].Signal {
			return list[i].Signal > list[j].Signal
		}
		return list[i].SSID < list[j].SSID
	})
	return list
}

// splitTerse splits nmcli -t output, where ":" inside a value is escaped.
func splitTerse(s string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case s[i] == ':':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(s[i])
		}
	}
	return append(out, cur.String())
}

func validWifi(ssid, password string) bool {
	if ssid == "" || len(ssid) > 32 || strings.HasPrefix(ssid, "-") || strings.HasPrefix(password, "-") {
		return false
	}
	return password == "" || (len(password) >= 8 && len(password) <= 64)
}

func ConnectWifi(ctx context.Context, ssid, password string) error {
	if !validWifi(ssid, password) {
		return ErrBadSSID
	}
	args := []string{"--wait", "40", "device", "wifi", "connect", ssid}
	if password != "" {
		args = append(args, "password", password)
	}
	if _, err := run.Output(ctx, 45*time.Second, "nmcli", args...); err != nil {
		return fmt.Errorf("wi-fi: %w", err)
	}
	return nil
}
