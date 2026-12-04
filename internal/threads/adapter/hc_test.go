package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeHC answers each command by its first words and records every call.
type fakeHC struct {
	calls   []string
	replies map[string]reply
}

type reply struct {
	out  string
	code int
}

func (f *fakeHC) run(name string, args ...string) ([]byte, int, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, line)
	for prefix, r := range f.replies {
		if strings.HasPrefix(line, prefix) {
			return []byte(r.out), r.code, nil
		}
	}
	return nil, 1, nil
}

func newHC(f *fakeHC, env map[string]string) HC {
	return HC{Run: f.run, Getenv: func(k string) string { return env[k] }, LookPath: func(string) (string, error) { return "/bin/hc", nil }, Home: "/home/u"}
}

var spec = Spec{Name: "bushi-x-1", Dir: "/w/x-2", Env: map[string]string{"BUSHI_THREAD": "1"}, Argv: []string{"claude", "--permission-mode", "auto"}, Brief: "<bushi-thread task=x thread=1> read your task document", Labels: map[string]string{"bushi.task": "x"}}

func happy() *fakeHC {
	return &fakeHC{replies: map[string]reply{
		"hc get t1f7 --json":      {out: `{"address":"t1f7","labels":{"herdr.space":"sp1"}}`},
		"hc run ":                 {out: `{"address":"t2a0","labels":{}}`},
		"hc wait t2a0 --json":     {out: `{"terminal":"t2a0","ended":true,"reason":"status","status":"idle","turn":1,"children":[]}`},
		"hc send ":                {out: `{"turn":1,"started":true}`},
		"hc get t2a0 --json":      {out: `{"address":"t2a0","labels":{"herdr.tab":"tb9"}}`},
		"herdr-app do tab.rename": {},
	}}
}

func TestDetectNeedsAHerdrTerminalAndHC(t *testing.T) {
	f := &fakeHC{}
	h := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"})
	if !h.Detect() {
		t.Fatal("not detected inside a Herdr terminal with hc")
	}
	if newHC(f, nil).Detect() {
		t.Fatal("detected outside a Herdr terminal")
	}
	h.LookPath = func(string) (string, error) { return "", errors.New("missing") }
	if h.Detect() {
		t.Fatal("detected without hc on PATH")
	}
}

func TestWorktreeDirFollowsHerdrsDefaultAndItsSetting(t *testing.T) {
	home := t.TempDir()
	h := HC{Home: home}
	got, err := h.WorktreeDir("/src/bushi", "feat/x-2-two")
	if err != nil || got != filepath.Join(home, ".herdr", "worktrees", "bushi", "feat-x-2-two") {
		t.Fatalf("default = %q, %v", got, err)
	}
	cfg := filepath.Join(home, ".config", "herdr-app")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"worktrees":{"directory":"/trees"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := h.WorktreeDir("/src/bushi", "feat/x-2-two"); err != nil || got != "/trees/bushi/feat-x-2-two" {
		t.Fatalf("with worktrees.directory = %q, %v", got, err)
	}
}

func TestLaunchStartsWithoutAPromptWaitsSendsTheBriefAndNamesTheTab(t *testing.T) {
	f := happy()
	got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec)
	if err != nil || got.Handle != "t2a0" || got.Blocked != "" || len(got.Notes) != 0 {
		t.Fatalf("Launch = %+v, %v", got, err)
	}
	want := []string{
		"hc get t1f7 --json",
		"hc run --bg --json --name bushi-x-1 --cwd /w/x-2 --outlive-parent --label herdr.space=sp1 --label bushi.task=x -- env BUSHI_THREAD=1 claude --permission-mode auto",
		"hc wait t2a0 --json --timeout 180",
		"hc send t2a0 <bushi-thread task=x thread=1> read your task document --json",
		"hc get t2a0 --json",
		"herdr-app do tab.rename --id tb9 --name bushi-x-1",
	}
	if strings.Join(f.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(f.calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestLaunchBlockedAtStartUpNeverSendsOrPressesKeys(t *testing.T) {
	f := happy()
	f.replies["hc wait t2a0 --json"] = reply{out: `{"terminal":"t2a0","ended":true,"reason":"status","status":"blocked","turn":0,"children":[]}`}
	got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec)
	if err != nil || got.Handle != "t2a0" || got.Blocked != "trust" {
		t.Fatalf("Launch = %+v, %v", got, err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "hc send") || strings.HasPrefix(c, "hc keys") {
			t.Fatalf("typed into a blocked thread: %q", c)
		}
	}
}

func TestLaunchReadsTheThreadsStatusWhenAMessageEndsTheWait(t *testing.T) {
	message := reply{out: `{"terminal":"t2a0","ended":false,"reason":"message","turn":0,"children":[]}`}
	f := happy()
	f.replies["hc wait t2a0 --json"] = message
	f.replies["hc get t2a0 --json"] = reply{out: `{"address":"t2a0","labels":{},"status":{"app":"claude-code","kind":"permission","msg":"trust this folder","state":"blocked"}}`}
	got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec)
	if err != nil || got.Handle != "t2a0" || got.Blocked != "trust" {
		t.Fatalf("blocked: Launch = %+v, %v", got, err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "hc send") || strings.HasPrefix(c, "hc keys") {
			t.Fatalf("typed into a blocked thread: %q", c)
		}
	}
	f = happy()
	f.replies["hc wait t2a0 --json"] = message
	f.replies["hc get t2a0 --json"] = reply{out: `{"address":"t2a0","labels":{"herdr.tab":"tb9"},"status":{"state":"idle"}}`}
	got, err = newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec)
	if err != nil || got.Blocked != "" || !slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "hc send t2a0 ") }) {
		t.Fatalf("idle: Launch = %+v, %v, calls %v", got, err, f.calls)
	}
	f = happy()
	f.replies["hc wait t2a0 --json"] = message
	f.replies["hc get t2a0 --json"] = reply{out: `{"address":"t2a0","labels":{},"status":{"state":"working"}}`}
	if got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec); err == nil || got.Handle != "t2a0" {
		t.Fatalf("still working: Launch = %+v, %v; want an error naming the handle", got, err)
	}
}

func TestLaunchReportsABriefRefusedAsBlocked(t *testing.T) {
	f := happy()
	f.replies["hc send "] = reply{out: `{"error":{"kind":"blocked"}}`, code: 9}
	got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec)
	if err != nil || got.Blocked != "trust" {
		t.Fatalf("Launch = %+v, %v", got, err)
	}
	sends := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "hc send") {
			sends++
			if strings.Contains(c, "--force") {
				t.Fatalf("forced a send: %q", c)
			}
		}
	}
	if sends != 1 {
		t.Fatalf("brief sent %d times, want once", sends)
	}
}

func TestLaunchFailsWhenTheThreadEndsOrNeverSettles(t *testing.T) {
	for name, out := range map[string]string{
		"exit":    `{"terminal":"t2a0","ended":true,"reason":"exit","exit_code":1,"turn":0,"children":[]}`,
		"timeout": `{"terminal":"t2a0","ended":false,"reason":"timeout","status":"working","turn":0,"children":[]}`,
	} {
		f := happy()
		f.replies["hc wait t2a0 --json"] = reply{out: out}
		got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec)
		if err == nil || got.Handle != "t2a0" {
			t.Errorf("%s: Launch = %+v, %v; want an error naming the handle", name, got, err)
		}
	}
}

func TestLaunchFailsWhenHCRunFails(t *testing.T) {
	f := happy()
	f.replies["hc run "] = reply{out: `{"error":{"kind":"invalid_params","message":"name taken"}}`, code: 2}
	if got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec); err == nil || got.Handle != "" || !strings.Contains(err.Error(), "name taken") {
		t.Fatalf("Launch = %+v, %v", got, err)
	}
}

func TestATabThatCannotBeRenamedIsANoteNotAFailure(t *testing.T) {
	f := happy()
	f.replies["herdr-app do tab.rename"] = reply{out: "no such tab", code: 1}
	got, err := newHC(f, map[string]string{"HC_TERMINAL_ID": "t1f7"}).Launch(spec)
	if err != nil || got.Handle != "t2a0" || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "tab") {
		t.Fatalf("Launch = %+v, %v", got, err)
	}
}
