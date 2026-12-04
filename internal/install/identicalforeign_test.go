package install

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/jsonedit"
)

func TestDoctorDoesNotFlagAPreexistingValueEqualToBushis(t *testing.T) {
	t.Parallel()
	opts, settings := seedAdapter(t, setup(t))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	editSettings(t, settings, jsonedit.SetOp([]string{"permissions", "deny"}, []byte(`["Read(~/.ssh/*)"]`)))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}

	for _, f := range Check(opts.Adapter, opts.BushiPath) {
		if f.ID == "artifacts" && f.Level != check.OK {
			t.Errorf("artifacts finding for a value equal to Bushi's: %s", f.Message)
		}
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := string(read(t, settings)); !strings.Contains(got, "Read(~/.ssh/*)") {
		t.Errorf("uninstall removed the user's own rule:\n%s", got)
	}
}
