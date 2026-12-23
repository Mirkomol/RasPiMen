package network

import "testing"

func TestParseWifi(t *testing.T) {
	got := parseWifi(" :40:WPA2:Home\n*:80:WPA2:Home\n :90::Cafe\\: free\n :10:WPA2:\n")
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0] != (Wifi{"Home", 80, "WPA2", true}) || got[1] != (Wifi{"Cafe: free", 90, "", false}) {
		t.Errorf("got %+v", got)
	}
}

func TestServeState(t *testing.T) {
	cases := []struct {
		in            string
		ours, foreign bool
	}{
		{`{}`, false, false},
		{`{"TCP":{"443":{"HTTPS":true}},"Web":{"pi.x.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8088"}}}}}`, true, false},
		{`{"TCP":{"443":{"HTTPS":true}},"Web":{"pi.x.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"}}}}}`, false, true},
		{`{"TCP":{"443":{"TCPForward":"127.0.0.1:9"}}}`, false, true},
		{`{"TCP":{"8443":{"HTTPS":true}},"Web":{"pi.x.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"}}}}}`, false, false},
	}
	for _, c := range cases {
		if o, f := serveState(c.in, "8088"); o != c.ours || f != c.foreign {
			t.Errorf("%s: ours=%v foreign=%v", c.in, o, f)
		}
	}
}

func TestValidWifi(t *testing.T) {
	for _, c := range [][2]string{{"", ""}, {"--help", ""}, {"Home", "short"}} {
		if validWifi(c[0], c[1]) {
			t.Errorf("%v accepted", c)
		}
	}
	if !validWifi("Home", "longenough") || !validWifi("Open", "") {
		t.Error("valid network rejected")
	}
}
