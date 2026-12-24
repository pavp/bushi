package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/taskdoc"
)

// rowBudgetDoc is a document for feat/demo with a budget of 5 whose one slice starts at main and ends with row.
func rowBudgetDoc(t *testing.T, repo, row string) string {
	t.Helper()
	base := shortRef(t, repo, "main")
	doc := strings.NewReplacer("base-commit: b850a76", "base-commit: "+base, "budget: 400", "budget: 5", "slices:\n", "slices:\n  - 1 demo T1 "+base+row+"\n").Replace(hookDoc)
	return putDoc(t, repo, "demo", doc)
}

func TestTheCommitHookMeasuresTheSliceAgainstItsRowBudget(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	rowBudgetDoc(t, repo, " budget=10")
	stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
		t.Errorf("6 lines against the row's budget of 10: %q", got)
	}
	stage(t, repo, "b.txt", "1\n2\n3\n4\n5\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
	for _, want := range []string{"11 changed lines", "budget of 10", "budget=exception", "slices"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
	rowBudgetDoc(t, repo, " budget=exception")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
		t.Errorf("under the row's budget=exception: %q", got)
	}
}

func TestTheTrackerNoticeNeverAsksForARowBudget(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: "+base+"\nbudget: 5\ndelivery: chain\nslices:\n  - 1 a T1 "+base+" budget=exception\n---\n")
	stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n7\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
	if strings.Contains(got, "end this slice's row") || !strings.Contains(got, "7 changed lines") || !strings.Contains(got, "a slice row's budget does not apply here") || !strings.Contains(got, "feat/x-<n>-<name>") {
		t.Errorf("reason on the tracker = %q", got)
	}
}

func TestTheCommitHookUsesTheDocumentBudgetForARowWithout(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	rowBudgetDoc(t, repo, "")
	stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n7\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); !strings.Contains(got, "budget of 5") {
		t.Errorf("7 lines against the document's budget of 5: %q", got)
	}
}

func TestTheCommitHookRefusesAnInvalidSliceBudget(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "1\n")
	for _, row := range []string{" budget=0", " budget=abc", " budget=-4"} {
		rowBudgetDoc(t, repo, row)
		got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
		for _, want := range []string{strings.TrimSpace(row), "is invalid", "budget=exception"} {
			if !strings.Contains(got, want) {
				t.Errorf("row%s: reason lacks %q: %q", row, want, got)
			}
		}
	}
	path := rowBudgetDoc(t, repo, "")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(src), "budget: 5", "budget: abc", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
	for _, want := range []string{"budget: abc", "is invalid"} {
		if !strings.Contains(got, want) {
			t.Errorf("document budget abc: reason lacks %q: %q", want, got)
		}
	}
}

func TestTheCommitHookMeasuresADocumentWithoutABudgetAgainstTheDefault(t *testing.T) {
	for name, budget := range map[string]string{"empty": "budget:\n", "missing": ""} {
		repo := repoOnBranch(t, "feat/demo")
		path := rowBudgetDoc(t, repo, "")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(src), "budget: 5\n", budget, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n")
		if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
			t.Errorf("%s budget, 6 lines: %q", name, got)
		}
		stage(t, repo, "b.txt", strings.Repeat("x\n", 415))
		if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); !strings.Contains(got, "budget of 400") {
			t.Errorf("%s budget, 421 lines: %q", name, got)
		}
	}
}

func TestTheCommitHookMeasuresADocumentWithoutABudgetAgainstTheConfigBudget(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	ten := 10
	cfg := config.Config{Schema: config.SchemaVersion}
	cfg.Thresholds.SliceBudget = &ten
	raw, _ := json.Marshal(cfg)
	if err := os.MkdirAll(filepath.Dir(config.Path(dir)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(dir), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	repo := repoOnBranch(t, "feat/demo")
	path := rowBudgetDoc(t, repo, "")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(src), "budget: 5\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "a.txt", strings.Repeat("x\n", 10))
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
		t.Errorf("10 lines against the config's budget of 10: %q", got)
	}
	stage(t, repo, "b.txt", "x\nx\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); !strings.Contains(got, "budget of 10") {
		t.Errorf("12 lines against the config's budget of 10: %q", got)
	}
}

func TestASliceForecastKeepsThePlanFingerprint(t *testing.T) {
	plan := func(row2 string) []byte {
		return []byte("---\ntask: x\nbudget: 400\nslices:\n  - 1 a T1 aaaaaaa\n" + row2 + "---\n\n## Tasks\n\n- [ ] T1 S1 a: a. Route: inline.\n- [ ] T2 S1 b: b. Route: inline.\n")
	}
	without := planFingerprint(plan("  - 2 b T2 bbbbbbb\n"))
	for _, row := range []string{"  - 2 b T2 bbbbbbb 100-200\n", "  - 2 b T2 300-450 bbbbbbb\n", "  - 2 b T2 bbbbbbb 100-200 budget=600\n"} {
		if got := planFingerprint(plan(row)); got != without {
			t.Errorf("%q changed the plan fingerprint", row)
		}
	}
	if planFingerprint(plan("  - 2 b T2 100-200\n")) != planFingerprint(plan("  - 2 b T2\n")) {
		t.Error("a forecast on an unstarted row changed the plan fingerprint")
	}
	if planFingerprint(plan("  - 2 b T2 bbbbbbb 100-200\n")) == planFingerprint(plan("")) {
		t.Error("the row with a forecast dropped out of the plan fingerprint")
	}
}

func TestASliceBudgetKeepsTheSliceInTheFingerprintAndSubstacks(t *testing.T) {
	plan := func(row2 string) []byte {
		return []byte("---\ntask: x\nbudget: 400\nsubstacks: 1\nslices:\n  - 1 a T1 aaaaaaa\n" + row2 + "---\n\n## Tasks\n\n- [ ] T1 S1 a: a. Route: inline.\n- [ ] T2 S1 b: b. Route: inline.\n")
	}
	with := plan("  - 2 b T2 bbbbbbb budget=600\n")
	if planFingerprint(with) != planFingerprint(plan("  - 2 b T2 bbbbbbb\n")) {
		t.Error("a slice budget changed the plan fingerprint")
	}
	if planFingerprint(with) == planFingerprint(plan("")) {
		t.Error("the row with a budget dropped out of the plan fingerprint")
	}
	if subs, ok := taskdoc.Substacks(with); !ok || len(subs) != 2 || subs[1].String() != "2-2" {
		t.Errorf("substacks = %v, %v, want 1-1, 2-2", subs, ok)
	}
}
