package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func vApproved(t *testing.T, repo, doc, src string) bool {
	t.Helper()
	writeGateDoc(t, repo, doc, src)
	return docState(t, repo, doc).Approved
}

func TestVProbeRenameVariantsKeepApproval(t *testing.T) {
	cases := map[string]func(string) string{
		"rename both": func(s string) string {
			s = strings.Replace(s, "  - 1 one T1\n", "  - 1 first T1\n", 1)
			return strings.Replace(s, "  - 2 two T2\n", "  - 2 second T2\n", 1)
		},
		"swap names": func(s string) string {
			s = strings.Replace(s, "  - 1 one T1\n", "  - 1 two T1\n", 1)
			return strings.Replace(s, "  - 2 two T2\n", "  - 2 one T2\n", 1)
		},
		"rename and start sha": func(s string) string {
			return strings.Replace(s, "  - 1 one T1\n", "  - 1 first T1 1092578\n", 1)
		},
	}
	for name, ch := range cases {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			approve(t, repo, doc, "stacked", "si, stacked")
			if !vApproved(t, repo, doc, ch(withLog("stacked", approval(2, "si, stacked")))) {
				t.Errorf("%s lost approval", name)
			}
			if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
				t.Errorf("%s refused: %q", name, got)
			}
		})
	}
}

func TestVProbeOtherChangesNeedApproval(t *testing.T) {
	cases := map[string]func(string) string{
		"swap tasks": func(s string) string {
			return strings.Replace(s, "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T2\n  - 2 two T1\n", 1)
		},
		"merge slices": func(s string) string {
			return strings.Replace(s, "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1)
		},
		"renumber": func(s string) string {
			return strings.Replace(s, "  - 2 two T2\n", "  - 3 two T2\n", 1)
		},
		"reorder rows": func(s string) string {
			return strings.Replace(s, "  - 1 one T1\n  - 2 two T2\n", "  - 2 two T2\n  - 1 one T1\n", 1)
		},
		"reorder tasks in slice": func(s string) string {
			s = strings.Replace(s, "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1)
			return s
		},
		"grow":            growPlan,
		"rename and grow": func(s string) string { return renameSlice(growPlan(s)) },
		"add slice": func(s string) string {
			s = strings.Replace(s, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
			return strings.Replace(s, "  - 2 two T2\n", "  - 2 two T2\n  - 3 three T3\n", 1)
		},
		"publish slice": func(s string) string { return strings.Replace(s, "slices:\n", "publish: slice\nslices:\n", 1) },
		"substacks cut": func(s string) string { return strings.Replace(s, "slices:\n", "substacks: 1\nslices:\n", 1) },
		"rename and publish": func(s string) string {
			return renameSlice(strings.Replace(s, "slices:\n", "publish: slice\nslices:\n", 1))
		},
	}
	for name, ch := range cases {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			approve(t, repo, doc, "stacked", "si, stacked")
			if vApproved(t, repo, doc, ch(withLog("stacked", approval(2, "si, stacked")))) {
				t.Errorf("%s kept approval", name)
			}
			refusedAsChanged(t, repo, name)
		})
	}
}

func TestVProbeLegacyAdoptionCannotApprove(t *testing.T) {
	type c struct {
		withCore bool
		change   func(string) string
		approved bool
	}
	pub := func(s string) string { return strings.Replace(s, "slices:\n", "publish: slice\nslices:\n", 1) }
	cases := map[string]c{
		"core rename":         {true, renameSlice, true},
		"nocore rename":       {false, renameSlice, true},
		"core grow":           {true, growPlan, true},
		"nocore grow":         {false, growPlan, true},
		"core publish":        {true, pub, true},
		"core waiting same":   {true, func(s string) string { return s }, false},
		"nocore waiting same": {false, func(s string) string { return s }, false},
	}
	for name, k := range cases {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			var src string
			if k.approved {
				approve(t, repo, doc, "stacked", "si, stacked")
				src = withLog("stacked", approval(2, "si, stacked"))
			} else {
				src = withLog("")
			}
			if k.withCore {
				saveLegacyState(t, repo, doc, fingerprint([]byte(src), true, true), fingerprint([]byte(src), false, true))
			} else {
				saveLegacyState(t, repo, doc, fingerprint([]byte(src), false, true), "")
			}
			changed := k.change(src)
			writeGateDoc(t, repo, doc, changed+"- L9 2026-12-02 note: upgrade\n")
			got := docState(t, repo, doc)
			same := k.change("x") == "x"
			if same {
				if got.Approved {
					t.Errorf("waiting legacy state approved: %+v", got)
				}
				if editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")) == "" {
					t.Errorf("waiting legacy plan let edit through")
				}
				return
			}
			if got.Approved {
				t.Errorf("legacy state approved a changed plan: %+v", got)
			}
			if editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")) == "" {
				t.Errorf("legacy changed plan let edit through")
			}
		})
	}
}

func TestVProbeLegacySkipCarried(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := withLog("")
	old := fingerprint([]byte(src), true, true)
	saveLegacyState(t, repo, doc, old, fingerprint([]byte(src), false, true))
	file, _ := planGateFile(repo)
	st, _ := loadPlanGate(file)
	a := st[realPath(doc)]
	a.Skip = old
	st[realPath(doc)] = a
	savePlanGate(file, "test", st)
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("legacy skip lost: %q", got)
	}
	writeGateDoc(t, repo, doc, renameSlice(src))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("skip lost on rename: %q", got)
	}
	writeGateDoc(t, repo, doc, growPlan(src))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got == "" {
		t.Errorf("skip survived a grown plan")
	}
}
