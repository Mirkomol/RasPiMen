package updates

import "testing"

func TestParse(t *testing.T) {
	got := parse("Listing...\nopenssl/stable-security,now 3.5.2 arm64 [upgradable from: 3.5.1]\nvim/stable 2:9.1 arm64 [upgradable from: 2:9.0]\n")
	if len(got) != 2 || !got[0].Security || got[1] != (Package{"vim", "2:9.0", "2:9.1", false}) {
		t.Errorf("got %+v", got)
	}
}
