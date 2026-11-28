package content

import "testing"

func TestGuardsCoverEveryCategoryOnce(t *testing.T) {
	seen := map[string]bool{}
	count := map[GuardCategory]int{}
	for _, g := range Guards() {
		if seen[g.Command] {
			t.Errorf("duplicate guard %q", g.Command)
		}
		seen[g.Command] = true
		count[g.Category]++
	}
	want := map[GuardCategory]int{GuardPublish: 4, GuardDestructiveGit: 8, GuardRemote: 4}
	for c, n := range want {
		if count[c] != n {
			t.Errorf("%s guards = %d, want %d", c, count[c], n)
		}
	}
	if len(count) != len(want) {
		t.Errorf("categories = %v", count)
	}
}

func TestDesiredStateCarriesTheGuards(t *testing.T) {
	s, err := Desired(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Guards) != len(Guards()) {
		t.Errorf("desired guards = %d, want %d", len(s.Guards), len(Guards()))
	}
}
