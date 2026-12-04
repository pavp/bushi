package claude

import (
	"os"
	"path/filepath"
	"regexp"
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

func TestAFencedHeadingOutsideSlicesKeepsEveryThreadApproved(t *testing.T) {
	F := strings.Repeat(string(rune(96)), 3)
	example := F + "\n## Slices\n- 3 1-2: q.go\n## Log\nnote text\n" + F + "\n"
	tasks := F + "\n- [ ] T9 S1 nine: z. Route: inline.\n" + F + "\n"
	// Each case inserts c[1] after anchor; every thread must keep it whole, except a task line of no slice, and be approved.
	for name, c := range map[string][2]string{
		"notes":               {"## Notes\n", "\nExample:\n\n" + example + "\nAfter the example.\n"},
		"specs":               {"- S1 [test]: \"x\"\n", "\n" + example + "\n- S2 [test]: \"after the example\"\n"},
		"task lines in notes": {"## Notes\n", "\n" + tasks + "\nAfter the tasks.\n"},
		"language tag":        {"## Notes\n", "\n" + F + "markdown\n## Slices\n- 9 1-2: q.go\n## Log\n" + F + "\n\nAfter.\n"},
		"two fences":          {"## Notes\n", "\n" + F + "\n## Slices\n" + F + "\n\nmid\n\n" + F + "\n## Tasks\n" + F + "\n"},
		"log":                 {"## Log\n", "\n" + F + "\n## Slices\n- 9 1-2: q.go\n" + F + "\n"},
	} {
		doc := strings.Replace(vParent(), c[0], c[0]+c[1], 1)
		if doc == vParent() {
			t.Fatalf("%s: anchor %q not found", name, c[0])
		}
		if r := taskdoc.Check("x", []byte(strings.Replace(doc, "BASE", "abc1234", 1))); len(r.Errors) != 0 {
			t.Fatalf("%s: plan invalid: %v", name, r.Errors)
		}
		repo, parent, src := bvApprovedParent(t, doc)
		if !vApproved(t, repo, parent) {
			t.Fatalf("%s: parent not approved", name)
		}
		for k := 1; k <= 3; k++ {
			w, _, err := threads.WorkerDocument(src, k, "abc1234")
			if err != nil {
				t.Errorf("%s: thread %d WorkerDocument: %v", name, k, err)
				continue
			}
			if !strings.Contains(string(w), strings.Replace(c[1], "- [ ] T9 S1 nine: z. Route: inline.\n", "", 1)) || strings.Contains(string(w), "T9") {
				t.Errorf("%s: thread %d lost the fenced example or the text after it:\n%s", name, k, w)
			}
			if err := vApprove(t, repo, parent, string(w)); err != nil {
				t.Errorf("%s: thread %d refused: %v", name, k, err)
			}
		}
	}
}

func TestAThreadThatChangesItsPlanIsRefused(t *testing.T) {
	F := strings.Repeat(string(rune(96)), 3)
	repo, parent, src := bvApprovedParent(t, vParent())
	w, _, err := threads.WorkerDocument(src, 2, "abc1234")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(w)
	if err := vApprove(t, repo, parent, doc); err != nil {
		t.Fatalf("the unchanged thread is refused: %v", err)
	}
	for name, c := range map[string][2]string{
		"after reordered":          {"after: 3:1 4:2,3", "after: 4:2,3 3:1"},
		"after zero-padded":        {"after: 3:1 4:2,3", "after: 3:01 4:2,3"},
		"foreign task line":        {"## Notes\n", "## Notes\n\n- [ ] T9 S1 nine: z. Route: inline.\n"},
		"threads line":             {"thread: 2\n", "thread: 2\nthreads: 3,4\n"},
		"own line trailing space":  {"- 4 50-60: d.go\n", "- 4 50-60: d.go \n"},
		"own line duplicated":      {"- 4 50-60: d.go\n", "- 4 50-60: d.go\n- 4 50-60: d.go\n"},
		"another thread's line":    {"- 4 50-60: d.go\n", "- 4 50-60: d.go\n- 6 1-2: z.go\n"},
		"fenced line of another":   {"- 4 50-60: d.go\n", "- 4 50-60: d.go\n" + F + "\n- 6 1-2: z.go\n" + F + "\n"},
		"slice number zero-padded": {"- 4 50-60: d.go", "- 04 50-60: d.go"},
		"files widened":            {"- 4 50-60: d.go", "- 4 50-60: **"},
	} {
		got := strings.Replace(doc, c[0], c[1], 1)
		if got == doc {
			t.Errorf("%s: the edit did not apply", name)
			continue
		}
		if vApprove(t, repo, parent, got) == nil {
			t.Errorf("%s: approved", name)
		}
	}
	// An own task fenced away would leave the thread's slice without its task line.
	var lines []string
	for _, l := range strings.Split(doc, "\n") {
		if strings.HasPrefix(l, "- [ ] T3 ") {
			l = F + "\n" + l + "\n" + F
		}
		lines = append(lines, l)
	}
	if got := strings.Join(lines, "\n"); got == doc {
		t.Errorf("own task fenced away: the edit did not apply")
	} else if vApprove(t, repo, parent, got) == nil {
		t.Errorf("own task fenced away: approved")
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

// A fenced example task line names no slice of the thread, so it never keeps the thread from being ready.
func TestAFencedExampleTaskDoesNotHoldAThreadBack(t *testing.T) {
	F := strings.Repeat(string(rune(96)), 3)
	doc := strings.Replace(strings.Replace(vParent(), "## Notes\n", "## Notes\n\n"+F+"\n- [ ] T9 S1 nine: z. Route: inline.\n"+F+"\n", 1), "BASE", "abc1234", 1)
	if r := taskdoc.Check("x", []byte(doc)); len(r.Errors) != 0 {
		t.Fatalf("plan invalid: %v", r.Errors)
	}
	repo := repoOnBranch(t, "feat/x")
	for k := 1; k <= 3; k++ {
		w, _, err := threads.WorkerDocument([]byte(doc), k, "abc1234")
		if err != nil {
			t.Fatalf("thread %d: %v", k, err)
		}
		done := regexp.MustCompile("(?m)^- \\[[ ?]\\] (T[1-8] )").ReplaceAll(w, []byte("- [x] $1"))
		for _, why := range notReady(repo, repo, done, nil) {
			if strings.HasPrefix(why, "tasks left") {
				t.Errorf("thread %d with its own tasks done is not ready: %s", k, why)
			}
		}
		if next, ok := taskdoc.NextTask(done); ok {
			t.Errorf("thread %d: NextTask names %s with its own tasks done", k, next.ID)
		}
	}
}
