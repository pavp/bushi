package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/threads"
)

var vFence = strings.Repeat(string(rune(96)), 3)

func vF(s string) string { return strings.ReplaceAll(s, "FENCE", vFence) }

// vParent: six slices in two substacks, with after:, threads: and ## Slices.
func vParent() string {
	s := strings.Replace(sixDoc, "substacks: 2,4\n", "substacks: 2,4\nafter: 2:1 3:1 4:2,3 6:5\nthreads: 1,2 3,4 5,6\n", 1)
	return strings.Replace(s, "## Notes\n", "## Slices\n\n- 1 100-200: a.go\n- 2 100-200: b/**\n- 3 300-400: c/**, cmd/c.go\n- 4 50-60: d.go\n- 5 1-2: e.go\n\n## Notes\n", 1)
}

// vSetup approves vParent and returns repo, parent path and thread 2's WorkerDocument (slices 3,4).
func vSetup(t *testing.T) (repo, parent string, worker []byte) {
	t.Helper()
	withBushiConfig(t)
	repo = repoOnBranch(t, "feat/x")
	parent = filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, parent, vParent())
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, parent, vParent()+approval(2, "yes, approved, chain")+"\n")
	if !vApproved(t, repo, parent) {
		t.Fatal("setup: parent not approved")
	}
	src, _ := os.ReadFile(parent)
	w, _, err := threads.WorkerDocument(src, 2, "abc1234")
	if err != nil {
		t.Fatal(err)
	}
	return repo, parent, w
}

func vApprove(t *testing.T, repo, parent string, doc string) error {
	t.Helper()
	w := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(w, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return ApproveThread(repo, parent, w)
}

func TestVWorkerDocumentOfAPlanWithKeysIsApprovedAndValid(t *testing.T) {
	repo, parent, w := vSetup(t)
	t.Logf("worker doc:\n%s", w)
	if err := vApprove(t, repo, parent, string(w)); err != nil {
		t.Fatalf("WorkerDocument output refused: %v", err)
	}
	res := taskdoc.Check("x", w)
	for _, e := range res.Errors {
		t.Errorf("worker doc check error: %v", e)
	}
	src, _ := os.ReadFile(parent)
	w1, _, err := threads.WorkerDocument(src, 1, "abc1234")
	if err != nil {
		t.Fatal(err)
	}
	if err := vApprove(t, repo, parent, string(w1)); err != nil {
		t.Fatalf("thread 1 WorkerDocument refused: %v", err)
	}
	w3, _, err := threads.WorkerDocument(src, 3, "abc1234")
	if err != nil {
		t.Fatal(err)
	}
	if err := vApprove(t, repo, parent, string(w3)); err != nil {
		t.Fatalf("thread 3 WorkerDocument refused: %v", err)
	}
}

func TestVWorkerApprovalRefusesEveryDifference(t *testing.T) {
	repo, parent, w := vSetup(t)
	doc := string(w)
	cases := map[string]func(string) string{
		"line missing":     func(s string) string { return strings.Replace(s, "- 4 50-60: d.go\n", "", 1) },
		"path widened":     func(s string) string { return strings.Replace(s, "- 4 50-60: d.go", "- 4 50-60: d.go, x/**", 1) },
		"path changed":     func(s string) string { return strings.Replace(s, "- 4 50-60: d.go", "- 4 50-60: e.go", 1) },
		"forecast changed": func(s string) string { return strings.Replace(s, "- 4 50-60: d.go", "- 4 50-61: d.go", 1) },
		"order swapped":    func(s string) string { return strings.Replace(s, "c/**, cmd/c.go", "cmd/c.go, c/**", 1) },
		"other slice line": func(s string) string { return strings.Replace(s, "- 3 300-400", "- 1 100-200: a.go\n- 3 300-400", 1) },
		"invalid own line": func(s string) string { return strings.Replace(s, "- 4 50-60: d.go", "- 4 50-60: ../d.go", 1) },
		"fenced own line": func(s string) string {
			return strings.Replace(s, "- 4 50-60: d.go\n", vF("FENCE\n- 4 50-60: d.go\nFENCE\n"), 1)
		},
		"dup widened last": func(s string) string {
			return strings.Replace(s, "- 4 50-60: d.go\n", "- 4 50-60: d.go\n- 4 50-60: d.go, x/**\n", 1)
		},
		"after removed":       func(s string) string { return strings.Replace(s, "after: 3:1 4:2,3", "after: 3:1", 1) },
		"after widened":       func(s string) string { return strings.Replace(s, "after: 3:1 4:2,3", "after: 3:1,2 4:2,3", 1) },
		"after narrowed":      func(s string) string { return strings.Replace(s, "after: 3:1 4:2,3", "after: 3:1 4:3", 1) },
		"after foreign slice": func(s string) string { return strings.Replace(s, "after: 3:1 4:2,3", "after: 2:1 3:1 4:2,3", 1) },
		"after line gone":     func(s string) string { return strings.Replace(s, "after: 3:1 4:2,3\n", "", 1) },
		"section gone": func(s string) string {
			i := strings.Index(s, "## Slices")
			j := strings.Index(s, "## Notes")
			return s[:i] + s[j:]
		},
	}
	if !strings.Contains(doc, "after: 3:1 4:2,3\n") || !strings.Contains(doc, "- 4 50-60: d.go\n") {
		t.Fatalf("unexpected worker doc:\n%s", doc)
	}
	for name, edit := range cases {
		got := edit(doc)
		if got == doc {
			t.Errorf("%s: edit did not apply", name)
			continue
		}
		err := vApprove(t, repo, parent, got)
		t.Logf("%-20s -> %v", name, err)
		if err == nil {
			t.Errorf("%s: approved", name)
		}
	}
}

func TestVWorkerApprovalRefusesLinesSliceSurfacesDrops(t *testing.T) {
	repo, parent, w := vSetup(t)
	doc := string(w)
	cases := map[string]func(string) string{
		"fenced foreign": func(s string) string {
			return strings.Replace(s, "- 3 300-400", vF("FENCE\n- 1 1-2: secret/**\nFENCE\n- 3 300-400"), 1)
		},
		"invalid foreign": func(s string) string { return strings.Replace(s, "- 3 300-400", "- 1 1-2: /etc/**\n- 3 300-400", 1) },
		"dup widened first": func(s string) string {
			return strings.Replace(s, "- 4 50-60: d.go\n", "- 4 50-60: d.go, x/**\n- 4 50-60: d.go\n", 1)
		},
		"leading zero":  func(s string) string { return strings.Replace(s, "- 4 50-60: d.go", "- 4 050-60: d.go", 1) },
		"threads added": func(s string) string { return strings.Replace(s, "thread: 2\n", "thread: 2\nthreads: 3 4\n", 1) },
		"after zero":    func(s string) string { return strings.Replace(s, "after: 3:1 4:2,3", "after: 3:1 4:02,3", 1) },
	}
	for name, edit := range cases {
		got := edit(doc)
		if got == doc {
			t.Errorf("%s: edit did not apply", name)
			continue
		}
		if err := vApprove(t, repo, parent, got); err == nil {
			t.Errorf("%s: a thread document that differs from the plan as written was approved", name)
		}
	}
}

func TestVFingerprintChangesOnEveryKeyChange(t *testing.T) {
	base := vParent()
	fp := planFingerprint([]byte(base))
	cases := map[string]string{
		"after change":     strings.Replace(base, "6:5", "6:4,5", 1),
		"after removed":    strings.Replace(base, "after: 2:1 3:1 4:2,3 6:5\n", "", 1),
		"threads change":   strings.Replace(base, "threads: 1,2 3,4", "threads: 1,2 3", 1),
		"threads removed":  strings.Replace(base, "threads: 1,2 3,4 5,6\n", "", 1),
		"surface path":     strings.Replace(base, "- 5 1-2: e.go", "- 5 1-2: e.go, f.go", 1),
		"surface order":    strings.Replace(base, "c/**, cmd/c.go", "cmd/c.go, c/**", 1),
		"surface forecast": strings.Replace(base, "- 5 1-2", "- 5 1-3", 1),
		"surface added":    strings.Replace(base, "- 5 1-2: e.go\n", "- 5 1-2: e.go\n- 6 1-2: g.go\n", 1),
		"surface removed":  strings.Replace(base, "- 5 1-2: e.go\n", "", 1),
	}
	for name, s := range cases {
		if s == base {
			t.Errorf("%s: did not apply", name)
		}
		if planFingerprint([]byte(s)) == fp {
			t.Errorf("%s: fingerprint kept", name)
		}
	}
	if planFingerprint([]byte(strings.Replace(sixDoc, "## Notes\n", "## Slices\n\n## Notes\n", 1))) != planFingerprint([]byte(sixDoc)) {
		t.Errorf("empty ## Slices heading changed the fingerprint")
	}
}

func TestVApprovedPlanGainingAfterOrThreadsWaits(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"after":   func(s string) string { return strings.Replace(s, "slices:\n", "after: 2:1\nslices:\n", 1) },
		"threads": func(s string) string { return strings.Replace(s, "slices:\n", "threads: 1 2\nslices:\n", 1) },
	} {
		repo, doc := gateRepo(t, "")
		approve(t, repo, doc, "chain", "yes, approved, chain")
		if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "main.go")); got != "" {
			t.Fatalf("setup: %s", got)
		}
		src, _ := os.ReadFile(doc)
		writeGateDoc(t, repo, doc, edit(string(src)))
		if editRefusal(t, repo, "Edit", filepath.Join(repo, "main.go")) == "" {
			t.Errorf("%s added after approval passed the gate", name)
		}
	}
}

func TestVWorkerDocumentOfAPlanWithFencedSlicesLinesIsApproved(t *testing.T) {
	for name, body := range map[string]string{
		"fenced own":     "FENCE\n- 3 1-2: example/**\nFENCE\n",
		"fenced foreign": "FENCE\n- 1 1-2: example/**\nFENCE\n",
		"fenced text":    "FENCE\nnot a line\nFENCE\n",
	} {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		parent := filepath.Join(repo, ".bushi", "tasks", "x.md")
		doc := strings.Replace(vParent(), "- 5 1-2: e.go\n", "- 5 1-2: e.go\n"+vF(body), 1)
		writeGateDoc(t, repo, parent, doc)
		userSays(t, repo, "yes, approved, chain")
		writeGateDoc(t, repo, parent, doc+approval(2, "yes, approved, chain")+"\n")
		src, _ := os.ReadFile(parent)
		for k := 1; k <= 3; k++ {
			w, _, err := threads.WorkerDocument(src, k, "abc1234")
			if err != nil {
				t.Errorf("%s: thread %d: %v", name, k, err)
				continue
			}
			if err := vApprove(t, repo, parent, string(w)); err != nil {
				t.Errorf("%s: thread %d refused: %v", name, k, err)
			}
		}
	}
}

func TestVANumberWithALeadingZeroIsAFormatError(t *testing.T) {
	clean := strings.Replace(vParent(), "BASE", "abc1234", 1)
	if r := taskdoc.Check("x", []byte(clean)); len(r.Errors) != 0 {
		t.Fatalf("the plan without leading zeros: errors %v", r.Errors)
	}
	for name, doc := range map[string]string{
		"slices line": strings.Replace(clean, "- 3 300-400:", "- 03 300-400:", 1),
		"forecast":    strings.Replace(clean, "- 4 50-60:", "- 4 050-60:", 1),
		"after slice": strings.Replace(clean, "after: 2:1 3:1", "after: 2:1 03:1", 1),
		"after need":  strings.Replace(clean, "4:2,3", "4:02,3", 1),
		"threads":     strings.Replace(clean, "threads: 1,2 3,4", "threads: 01,2 3,4", 1),
	} {
		if r := taskdoc.Check("x", []byte(doc)); len(r.Errors) == 0 {
			t.Errorf("%s: a number with a leading zero validated", name)
		}
	}
}
