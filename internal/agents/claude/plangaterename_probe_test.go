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

func TestVProbeLegacyAdoptionCannotApprove(t *testing.T) {
	for name, core := range map[string]string{"core waiting same": "named core", "nocore waiting same": ""} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			saveLegacyState(t, repo, doc, "named plan", core)
			writeGateDoc(t, repo, doc, withLog("")+"- L9 2026-12-02 note: upgrade\n")
			if got := docState(t, repo, doc); got.Approved {
				t.Errorf("waiting legacy state approved: %+v", got)
			}
			if editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")) == "" {
				t.Errorf("waiting legacy plan let edit through")
			}
		})
	}
}

func TestVProbeLegacySkipCarried(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := withLog("")
	saveLegacyState(t, repo, doc, "named plan", "named core")
	file, _ := planGateFile(repo)
	st, _ := loadPlanGate(file)
	a := st[realPath(doc)]
	a.Skip = "named plan"
	st[realPath(doc)] = a
	savePlanGate(file, "test", st)
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("legacy skip lost: %q", got)
	}
	writeGateDoc(t, repo, doc, renameSlice(src))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("skip lost on rename: %q", got)
	}
}
