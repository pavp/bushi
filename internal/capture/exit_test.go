package capture

import "testing"

func TestSavedExitReadsWhatWithExitWrote(t *testing.T) {
	for _, exit := range []int{0, 3, 255, -1} {
		saved := WithExit([]byte("out\n"), exit)
		if got := SavedExit(saved); got == nil || *got != exit {
			t.Errorf("exit %d saved in %q reads as %v", exit, saved, got)
		}
		if got := texts(Parse(saved).Lines); len(got) != 1 || got[0] != "out" {
			t.Errorf("lines with exit %d = %q, want only the output", exit, got)
		}
	}
	if got := SavedExit([]byte("out\n")); got != nil {
		t.Errorf("exit of a plain file = %d, want none", *got)
	}
}
