package services

import (
	"errors"
	"testing"
)

func TestMerge(t *testing.T) {
	got, err := merge(
		`[{"unit":"ssh.service","load":"loaded","active":"active","sub":"running","description":"SSH"},
		  {"unit":"getty@tty1.service","load":"loaded","active":"active","sub":"running","description":"Getty"},
		  {"unit":"ghost.service","load":"not-found","active":"inactive","sub":"dead","description":"ghost"}]`,
		`[{"unit_file":"ssh.service","state":"enabled","preset":"enabled"},
		  {"unit_file":"getty@.service","state":"enabled","preset":null},
		  {"unit_file":"idle.service","state":"disabled","preset":null}]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d services: %+v", len(got), got)
	}
	if got[0].Unit != "getty@tty1.service" || got[0].Startup != "enabled" {
		t.Errorf("template instance: %+v", got[0])
	}
	if got[1].Unit != "idle.service" || got[1].Active != "inactive" {
		t.Errorf("unloaded unit: %+v", got[1])
	}
	if !got[2].Critical {
		t.Error("ssh must be marked critical")
	}
}

// validate is pure, so no test ever reaches systemctl.
func TestValidate(t *testing.T) {
	for _, unit := range []string{"--now.service", "a b.service", "x;y.service", "../x.service", "ssh.socket", ""} {
		if err := validate(unit, "start"); !errors.Is(err, ErrBadUnit) {
			t.Errorf("%q accepted: %v", unit, err)
		}
	}
	if err := validate("ssh.service", "mask"); !errors.Is(err, ErrBadAction) {
		t.Errorf("mask accepted: %v", err)
	}
	if err := validate(self, "stop"); !errors.Is(err, ErrSelf) {
		t.Errorf("self stop accepted: %v", err)
	}
	if err := validate("getty@tty1.service", "restart"); err != nil {
		t.Errorf("valid unit rejected: %v", err)
	}
}
