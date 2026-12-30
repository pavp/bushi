package testreach

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var storeModule = map[string]string{
	"go.mod": "module ex.test/m\n",
	"a/a.go": "package a\n\nfunc One() int { return 1 }\nfunc Two() int { return 2 }\n",
	"a/a_test.go": `package a

func TestOne(t *testing.T) { One() }
func TestTwo(t *testing.T) { Two() }
func TestFails(t *testing.T) {}
func TestSkips(t *testing.T) {}
func TestStartsItself(t *testing.T) { exec.Command(os.Args[0]).Run() }
func TestUnplaced(t *testing.T) {}
`,
}

var storeTests = []Test{{"a", "TestOne"}, {"a", "TestTwo"}, {"a", "TestFails"}, {"a", "TestSkips"}, {"a", "TestStartsItself"}, {"a", "TestUnplaced"}}

type outcome struct{ log, cover string }

// record keeps in s a run of the module in files that ended with outcomes.
func record(t *testing.T, s *Store, files map[string]string, outcomes map[string]outcome) {
	t.Helper()
	x, err := load(t, files)
	if err != nil {
		t.Fatal(err)
	}
	logs := t.TempDir()
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(logs, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("a.base", "mode: set\n")
	var tests []Test
	for name, run := range outcomes {
		put("a."+name+".log", run.log)
		put("a."+name+".cover", "mode: set\n"+run.cover)
		put("a."+name+".opened", "# test log\n")
		tests = append(tests, Test{"a", name})
	}
	if err := s.Record(x, logs, tests); err != nil {
		t.Fatal(err)
	}
}

// recorded is the path of a store holding one run of storeTests.
func recorded(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bushi", "passes.json")
	s := OpenStore(path, "go1")
	record(t, s, storeModule, map[string]outcome{
		"TestOne":          {"--- PASS: TestOne (0.10s)\nPASS\n", "ex.test/m/a/a.go:3.16,3.28 1 1\n"},
		"TestTwo":          {"--- PASS: TestTwo (2.50s)\nPASS\n", "ex.test/m/a/a.go:4.16,4.28 1 1\n"},
		"TestFails":        {"--- FAIL: TestFails (0.00s)\nFAIL\n", ""},
		"TestSkips":        {"--- SKIP: TestSkips (0.00s)\nPASS\n", ""},
		"TestStartsItself": {"--- PASS: TestStartsItself (0.00s)\nPASS\n", ""},
		"TestUnplaced":     {"--- PASS: TestUnplaced (0.00s)\nPASS\n", "ex.test/m/a/gone.go:1.1,2.2 1 1\n"},
	})
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func changedNames(t *testing.T, s *Store, edit func(files map[string]string)) (names []string) {
	t.Helper()
	files := map[string]string{}
	for name, text := range storeModule {
		files[name] = text
	}
	edit(files)
	x, err := load(t, files)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range s.Changed(x, storeTests) {
		names = append(names, test.Name)
	}
	return names
}

func TestOnlyATestWhosePassStillHoldsIsLeftOut(t *testing.T) {
	path := recorded(t)
	always := []string{"TestFails", "TestSkips", "TestStartsItself", "TestUnplaced"}
	for _, c := range []struct {
		name, setup string
		edit        func(files map[string]string)
		want        []string
	}{
		{"nothing changed", "go1", func(map[string]string) {}, always},
		{"a function one test runs", "go1", func(f map[string]string) {
			f["a/a.go"] = "package a\n\nfunc One() int { return 1 }\nfunc Two() int { return 3 }\n"
		}, append(slices.Clone(always), "TestTwo")},
		{"another Go version", "go2", func(map[string]string) {}, []string{"TestOne", "TestTwo", "TestFails", "TestSkips", "TestStartsItself", "TestUnplaced"}},
	} {
		if got := changedNames(t, OpenStore(path, c.setup), c.edit); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v run, want %v", c.name, got, c.want)
		}
	}
}

func TestAnUnreadableStoreKnowsNoPass(t *testing.T) {
	path := recorded(t)
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := changedNames(t, OpenStore(path, "go1"), func(map[string]string) {}); len(got) != len(storeTests) {
		t.Errorf("%v run, want all of them", got)
	}
}

func TestTheSlowestTestsComeFirstAfterTheUnknownOnes(t *testing.T) {
	tests := []Test{{"a", "TestOne"}, {"a", "TestTwo"}, {"a", "TestNew"}}
	OpenStore(recorded(t), "go1").SlowestFirst(tests)
	if want := []Test{{"a", "TestNew"}, {"a", "TestTwo"}, {"a", "TestOne"}}; !slices.Equal(tests, want) {
		t.Errorf("order %v, want %v", tests, want)
	}
}

func TestUndoingAChangeBringsBackThePassItHad(t *testing.T) {
	pass := outcome{"--- PASS: TestTwo (2.50s)\nPASS\n", "ex.test/m/a/a.go:4.16,4.28 1 1\n"}
	fail := outcome{"--- FAIL: TestTwo (2.50s)\nFAIL\n", ""}
	returns := func(n int) map[string]string {
		files := maps.Clone(storeModule)
		files["a/a.go"] = strings.Replace(files["a/a.go"], "return 2", fmt.Sprint("return ", n), 1)
		return files
	}
	type run struct {
		returns int
		outcome outcome
	}
	for _, c := range []struct {
		name string
		then []run
		runs bool
	}{
		{"it passed on the change too", []run{{3, pass}}, false},
		{"it failed on the change", []run{{3, fail}}, false},
		{"it failed again on what it had passed on", []run{{2, fail}}, true},
		{"it passed on as many changes as are kept", []run{{3, pass}, {4, pass}, {5, pass}, {6, pass}}, true},
	} {
		s := OpenStore(recorded(t), "go1")
		for _, r := range c.then {
			record(t, s, returns(r.returns), map[string]outcome{"TestTwo": r.outcome})
		}
		if got := changedNames(t, s, func(map[string]string) {}); slices.Contains(got, "TestTwo") != c.runs {
			t.Errorf("%s: %v run, want TestTwo among them: %v", c.name, got, c.runs)
		}
	}
	s := OpenStore(recorded(t), "go1")
	record(t, s, returns(3), map[string]outcome{"TestTwo": fail})
	if got := changedNames(t, s, func(f map[string]string) { maps.Copy(f, returns(3)) }); !slices.Contains(got, "TestTwo") {
		t.Errorf("%v run, though TestTwo failed on this content", got)
	}
}
