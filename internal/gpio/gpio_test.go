package gpio

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	got := parse(` 0: ip    pu | hi // ID_SDA/GPIO0 = input
 2: no    pu | -- // GPIO2 = none
 3: a3    pu | hi // GPIO3 = SCL1
17: op dl pn | lo // GPIO17 = output
18: op -- pd | hi // GPIO18 = output
garbage
`)
	want := []Pin{
		{0, "input", "high", "up", "input"},
		{2, "none", "", "up", "none"},
		{3, "alt", "high", "up", "SCL1"},
		{17, "output", "low", "none", "output"},
		{18, "output", "high", "down", "output"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("pin %d: got %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestArgs(t *testing.T) {
	ok, err := Change{Mode: "output", Level: "high"}.args(17)
	if err != nil || strings.Join(ok, " ") != "set 17 op dh" {
		t.Errorf("got %v %v", ok, err)
	}
	for _, c := range []Change{{}, {Mode: "output"}, {Mode: "input", Pull: "x"}, {Mode: "a3"}} {
		if _, err := c.args(17); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	if _, err := (Change{Mode: "input", Pull: "up"}).args(28); err == nil {
		t.Error("pin 28 accepted")
	}
}
