package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/threads"
)

func bvApprovedParent(t *testing.T, doc string) (string, string, []byte) {
	t.Helper()
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	parent := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, parent, doc)
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, parent, doc+approval(2, "yes, approved, chain")+"\n")
	src, _ := os.ReadFile(parent)
	return repo, parent, src
}

func TestBVFenced(t *testing.T) {
	F := strings.Repeat(string(rune(96)), 3)
	for name, body := range map[string]string{
		"lang tag own":    F + "md\n- 3 1-2: example/**\n" + F + "\n",
		"two blocks":      F + "\n- 4 1-2: x/**\n" + F + "\n\n" + F + "\n- 6 9-9: y.go\n" + F + "\n",
		"foreign thread3": F + "\n- 6 1-2: z/**\n" + F + "\n",
	} {
		doc := strings.Replace(vParent(), "- 5 1-2: e.go\n", "- 5 1-2: e.go\n"+body, 1)
		if r := taskdoc.Check("x", []byte(strings.Replace(doc, "BASE", "abc1234", 1))); len(r.Errors) != 0 {
			t.Logf("%s: parent invalid: %v", name, r.Errors)
		}
		repo, parent, src := bvApprovedParent(t, doc)
		if !vApproved(t, repo, parent) {
			t.Errorf("%s: parent not approved", name)
			continue
		}
		for k := 1; k <= 3; k++ {
			w, _, err := threads.WorkerDocument(src, k, "abc1234")
			if err != nil {
				t.Errorf("%s: thread %d WorkerDocument: %v", name, k, err)
				continue
			}
			if strings.Contains(string(w), "example") {
				t.Errorf("%s: thread %d kept fenced text", name, k)
			}
			if err := vApprove(t, repo, parent, string(w)); err != nil {
				t.Errorf("%s: thread %d refused: %v", name, k, err)
			} else {
				t.Logf("%s: thread %d approved", name, k)
			}
			// strictness: thread doc adding a fenced own-slice line must be refused
			own := map[int]string{1: "- 1 ", 2: "- 3 ", 3: "- 5 "}[k]
			i := strings.Index(string(w), "\n"+own)
			if i >= 0 {
				bad := string(w)[:i+1] + F + "\n" + own + "1-2: secret/**\n" + F + "\n" + string(w)[i+1:]
				if vApprove(t, repo, parent, bad) == nil {
					t.Errorf("%s: thread %d with an added fenced line was approved", name, k)
				}
			}
		}
	}
}

func TestBVZeros(t *testing.T) {
	clean := strings.Replace(vParent(), "BASE", "abc1234", 1)
	if r := taskdoc.Check("x", []byte(clean)); len(r.Errors) != 0 {
		t.Fatalf("clean: %v", r.Errors)
	}
	for name, doc := range map[string]string{
		"slices 03":     strings.Replace(clean, "- 3 300-400:", "- 03 300-400:", 1),
		"slices 00 low": strings.Replace(clean, "- 5 1-2:", "- 5 00-2:", 1),
		"high 060":      strings.Replace(clean, "- 4 50-60:", "- 4 50-060:", 1),
		"after 03:1":    strings.Replace(clean, "after: 2:1 3:1", "after: 2:1 03:1", 1),
		"after 6:05":    strings.Replace(clean, "6:5", "6:05", 1),
		"after +3":      strings.Replace(clean, "after: 2:1 3:1", "after: 2:1 +3:1", 1),
		"after 4:2,+3":  strings.Replace(clean, "4:2,3", "4:2,+3", 1),
		"threads 1,02":  strings.Replace(clean, "threads: 1,2 3,4", "threads: 1,02 3,4", 1),
		"threads +1,2":  strings.Replace(clean, "threads: 1,2 3,4", "threads: +1,2 3,4", 1),
	} {
		if doc == clean {
			t.Errorf("%s: no edit", name)
			continue
		}
		r := taskdoc.Check("x", []byte(doc))
		if len(r.Errors) == 0 {
			t.Errorf("%s: validated", name)
		} else {
			t.Logf("%s: %v", name, r.Errors[0])
		}
	}
	// zero low is valid canonical
	if r := taskdoc.Check("x", []byte(strings.Replace(clean, "- 5 1-2:", "- 5 0-2:", 1))); len(r.Errors) != 0 {
		t.Errorf("0-2 refused: %v", r.Errors)
	}
}
