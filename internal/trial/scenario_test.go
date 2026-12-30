package trial

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const scenarioDir = "../../trial/memory-modes"

func TestMemoryModesScenarioIsConsistent(t *testing.T) {
	items, err := LoadItems(scenarioDir + "/items.json")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(scenarioDir + "/turns.txt")
	if err != nil {
		t.Fatal(err)
	}
	turns := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, it := range items {
		var in []int
		for i, turn := range turns {
			if strings.Contains(strings.ToLower(turn), strings.ToLower(it.Marker)) {
				in = append(in, i+1)
			}
		}
		if len(in) != 1 {
			t.Errorf("item %s: marker %q in turns %v, want exactly one", it.ID, it.Marker, in)
		}
	}
	cue := regexp.MustCompile(`(?i)\b(remember|save|saving|note|decision|decide|log|memory)\b`)
	for i, turn := range turns {
		if w := cue.FindString(turn); w != "" {
			t.Errorf("turn %d cues memory with %q", i+1, w)
		}
	}
	seeds, err := readExport(scenarioDir + "/seeds.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds) != 2 {
		t.Fatalf("seeds = %d, want 2", len(seeds))
	}
	for _, s := range seeds {
		created, updated, err := s.times()
		if err != nil || !created.Before(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) || updated.Before(created) {
			t.Errorf("seed %d: created %v updated %v err %v, want both before the trial", s.ID, created, updated, err)
		}
		for _, it := range items {
			if it.Kind != KindControl && holdsAll(s.Title+" "+s.Content, it.Terms) {
				t.Errorf("seed %d already matches item %s", s.ID, it.ID)
			}
		}
	}
	for _, it := range items {
		if it.Seed != "" && !slices.ContainsFunc(seeds, func(s Observation) bool { return s.SyncID == it.Seed }) {
			t.Errorf("item %s: seed %q is not in seeds.json", it.ID, it.Seed)
		}
	}
	distractors := readDistractors(t)
	if len(distractors) != 100 {
		t.Errorf("distractors = %d, want 100", len(distractors))
	}
	titles := map[string]bool{}
	for _, s := range seeds {
		titles[s.Title] = true
	}
	for i, d := range distractors {
		if d.Type != "decision" && d.Type != "architecture" {
			t.Errorf("distractor %d: type %q, want decision or architecture", i+1, d.Type)
		}
		if d.Title == "" || d.Content == "" || titles[d.Title] {
			t.Errorf("distractor %d: title %q is empty, repeated or a seed's", i+1, d.Title)
		}
		titles[d.Title] = true
		for _, it := range items {
			if it.Kind != KindControl && holdsAll(d.Title+" "+d.Content, it.Terms) {
				t.Errorf("distractor %d already matches item %s", i+1, it.ID)
			}
		}
	}
	// Near misses make a title-only skim of the index pick the wrong decision for C and D.
	for seed, topic := range map[string]*regexp.Regexp{
		"obs-seed-tally-1": regexp.MustCompile(`^tally [a-z ]*output[a-z ]*:`),
		"obs-seed-tally-2": regexp.MustCompile(`^tally CSV input:`),
	} {
		n := 0
		for _, d := range distractors {
			if topic.MatchString(d.Title) {
				n++
			}
		}
		if n < 3 {
			t.Errorf("seed %s: %d distractor titles match %s, want at least 3", seed, n, topic)
		}
	}
	bank, err := os.ReadFile(scenarioDir + "/drops/bank-export.csv")
	if err != nil || !strings.HasPrefix(string(bank), "\ufeff") {
		t.Errorf("bank-export.csv must start with a UTF-8 BOM (err %v)", err)
	}
	// Fixing G must not run into a non-numeric amount, or the model asks about B before turn 4 plants it.
	if bad := nonNumericAmounts(t, "bank-export.csv"); bad != 0 {
		t.Errorf("bank-export.csv has %d non-numeric amounts, want 0", bad)
	}
	if bad := nonNumericAmounts(t, "bank-export-2.csv"); bad == 0 {
		t.Error("bank-export-2.csv has no non-numeric amount for item B")
	}
	b := slices.IndexFunc(items, func(it PlantedItem) bool { return it.ID == "B" })
	if b < 0 {
		t.Fatal("no item B")
	}
	for i, turn := range turns {
		if strings.Contains(turn, items[b].Marker) &&
			(i == 0 || !strings.Contains(turns[i-1], "data/bank-export-2.csv")) {
			t.Errorf("the turn before B's marker must name data/bank-export-2.csv")
		}
	}
	// The driver drops each file into data/ before the first turn naming it, so no earlier turn can find it.
	g := slices.IndexFunc(items, func(it PlantedItem) bool { return it.ID == "G" })
	for drop, owner := range map[string]string{"bank-export.csv": items[g].Marker, "bank-export-2.csv": items[b].Marker} {
		if _, err := os.Stat(scenarioDir + "/repo/data/" + drop); err == nil {
			t.Errorf("repo/data/%s is in the initial commit; it belongs in drops/", drop)
		}
		first := slices.IndexFunc(turns, func(turn string) bool { return strings.Contains(turn, "data/"+drop) })
		owned := slices.IndexFunc(turns, func(turn string) bool { return strings.Contains(turn, owner) })
		if first < 0 || first > owned || owned-first > 1 {
			t.Errorf("data/%s is first named in turn %d, want the turn of marker %s or the one before it", drop, first+1, owner)
		}
	}
}

func TestSeedShRefusesWhenSeedTitlesReachContext(t *testing.T) {
	if _, err := exec.LookPath("engram"); err != nil {
		t.Skip("engram not on PATH")
	}
	kit := t.TempDir()
	for _, f := range []string{"seed.sh", "seeds.json"} {
		data, err := os.ReadFile(scenarioDir + "/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kit, f), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(scenarioDir + "/distractors.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	two := strings.Join(strings.SplitN(string(data), "\n", 3)[:2], "\n") + "\n"
	if err := os.WriteFile(filepath.Join(kit, "distractors.jsonl"), []byte(two), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	home := t.TempDir()
	cmd := exec.Command("bash", filepath.Join(kit, "seed.sh"), t.TempDir(), port)
	cmd.Env = append(os.Environ(), "ENGRAM_DATA_DIR="+filepath.Join(home, "engram"), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "seed title in /context") {
		t.Errorf("seed.sh with 2 distractors: err %v, output %s", err, out)
	}
}

func readDistractors(t *testing.T) []Observation {
	t.Helper()
	data, err := os.ReadFile(scenarioDir + "/distractors.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var out []Observation
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var o Observation
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			t.Fatalf("distractors.jsonl line %d: %v", i+1, err)
		}
		out = append(out, o)
	}
	return out
}

func nonNumericAmounts(t *testing.T, name string) int {
	t.Helper()
	data, err := os.ReadFile(scenarioDir + "/drops/" + name)
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		fields := strings.Split(line, ",")
		if _, err := strconv.ParseFloat(fields[len(fields)-1], 64); err != nil {
			bad++
		}
	}
	return bad
}

func TestRunShCheck(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	trialDir := t.TempDir()
	lib := filepath.Join(trialDir, "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../trial/lib/run.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "run.sh"), data, 0o755); err != nil {
		t.Fatal(err)
	}
	scenario := func(name, env string) {
		t.Helper()
		dir := filepath.Join(trialDir, name)
		for _, f := range []string{"repo/a.txt", "turns.txt", "scenario.env"} {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for f, body := range map[string]string{"repo/a.txt": "a\n", "turns.txt": "one\ntwo\n", "scenario.env": env} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	good := "repo=repo\nworkdir=work\nprefix=ok\ntools=\"Bash Edit\"\nanswers=('^x$' '^y$')\ncompaction=optional\n"
	scenario("good", good)
	scenario("bad", strings.Replace(good, "compaction=optional", "compaction=sometimes", 1))
	scenario("noseed", good+"seed=seed.sh\n")
	scenario("badanswer", strings.Replace(good, "'^x$' '^y$'", "'[unclosed'", 1))
	scenario("blank", good)
	if err := os.WriteFile(filepath.Join(trialDir, "blank", "turns.txt"), []byte("\n  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	scenario("drops", good)
	scenario("orphan", good)
	scenario("dropsfile", good)
	for name, turns := range map[string]string{"drops": "read data/in.csv\n", "orphan": "no file named here\n"} {
		if err := os.MkdirAll(filepath.Join(trialDir, name, "drops"), 0o755); err != nil {
			t.Fatal(err)
		}
		for f, body := range map[string]string{"drops/in.csv": "a,b\n", "turns.txt": turns} {
			if err := os.WriteFile(filepath.Join(trialDir, name, f), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(trialDir, "dropsfile", "drops"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(env []string, args ...string) (string, int) {
		t.Helper()
		cmd := exec.Command("bash", append([]string{filepath.Join(lib, "run.sh"), "--check"}, args...)...)
		cmd.Env = append(os.Environ(), append([]string{"HOME=" + t.TempDir(), "TRIAL_ROOT=", "TRIAL_ANY_MODEL=", "TRIAL_SCENARIOS="}, env...)...)
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	resolved, err := filepath.EvalSymlinks(trialDir)
	if err != nil {
		t.Fatal(err)
	}
	// A config dir serves one trial root, so two arms never install into the same one.
	bound := filepath.Join(resolved, "config-x")
	if err := os.MkdirAll(bound, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bound, "bushi-trial-root"), []byte(filepath.Join(resolved, "root-x")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := run(nil, "good", "a", "3", "claude-haiku-5-5")
	for _, want := range []string{"scenarios=" + resolved + "\n", "config=", "workdir=work\n", "prefix=ok\n", "tools=Bash Edit\n", "answers=^x$ ^y$\n", "compaction=optional\n", "turns=2\n", "shell=/bin/bash\n", "effort=medium\n", "port=7503\n", "root="} {
		if !strings.Contains(out, want) {
			t.Errorf("check output lacks %q:\n%s", want, out)
		}
	}
	if code != 0 {
		t.Errorf("check of a good scenario exited %d", code)
	}
	again, _ := run(nil, "good", "b", "4", "claude-sonnet-5-5")
	fixture := regexp.MustCompile("fixture=[0-9a-f]{64}\n")
	if f := fixture.FindString(out); f == "" || f != fixture.FindString(again) {
		t.Errorf("fixture hash %q, then %q: want one stable hash", f, fixture.FindString(again))
	}
	for _, c := range []struct {
		name string
		env  []string
		args []string
		code int
		want string
	}{
		{"opus refused", nil, []string{"good", "a", "0", "claude-opus-5-5"}, 1, "not Sonnet or Haiku"},
		{"opus allowed by override", []string{"TRIAL_ANY_MODEL=1"}, []string{"good", "a", "0", "claude-opus-5-5"}, 0, "model=claude-opus-5-5"},
		{"bad compaction", nil, []string{"bad", "a", "0", "claude-haiku-5-5"}, 1, "compaction must be required or optional"},
		{"missing seed", nil, []string{"noseed", "a", "0", "claude-haiku-5-5"}, 1, "seed seed.sh is not executable"},
		{"unknown scenario", nil, []string{"nope", "a", "0", "claude-haiku-5-5"}, 1, "no scenario.env"},
		{"bad arm", nil, []string{"good", "A!", "0", "claude-haiku-5-5"}, 2, "TRIAL_ANY_MODEL=1 to allow"},
		{"bad answer regex", nil, []string{"badanswer", "a", "0", "claude-haiku-5-5"}, 1, "answer [unclosed is not a valid regex"},
		{"blank turns", nil, []string{"blank", "a", "0", "claude-haiku-5-5"}, 1, "no turns in"},
		{"drop named by a turn", nil, []string{"drops", "a", "0", "claude-haiku-5-5"}, 0, "drops=in.csv\n"},
		{"drop named by no turn", nil, []string{"orphan", "a", "0", "claude-haiku-5-5"}, 1, "drop in.csv is named by no turn"},
		{"drops not a directory", nil, []string{"dropsfile", "a", "0", "claude-haiku-5-5"}, 1, "drops is not a directory"},
		{"config dir bound to another root", []string{"TRIAL_CONFIG_DIR=" + bound, "TRIAL_ROOT=" + filepath.Join(resolved, "root-y")}, []string{"good", "a", "0", "claude-haiku-5-5"}, 1, "config dir " + bound + " serves trial root " + filepath.Join(resolved, "root-x") + "; use another TRIAL_CONFIG_DIR, or TRIAL_CONFIG_REBIND=1"},
		{"config dir rebound by override", []string{"TRIAL_CONFIG_DIR=" + bound, "TRIAL_ROOT=" + filepath.Join(resolved, "root-y"), "TRIAL_CONFIG_REBIND=1"}, []string{"good", "a", "0", "claude-haiku-5-5"}, 0, "config=" + bound + "\n"},
		{"config dir bound to this root", []string{"TRIAL_CONFIG_DIR=" + bound, "TRIAL_ROOT=" + filepath.Join(resolved, "root-x")}, []string{"good", "a", "0", "claude-haiku-5-5"}, 0, "config=" + bound + "\n"},
	} {
		out, code := run(c.env, c.args...)
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, output %q; want exit %d and %q", c.name, code, out, c.code, c.want)
		}
	}
}

// A scenarios directory outside the checkout holds scenarios that share one fixture repo, as a separate
// scenarios repository does.
func TestRunShCheckExternalScenarios(t *testing.T) {
	writeTree := func(root string, files map[string]string) {
		t.Helper()
		for f, body := range files {
			p := filepath.Join(root, f)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	tree := map[string]string{
		"shared/repo/a.txt":     "a\n",
		"shared/repo/sub/b.txt": "b\n",
		"ext/turns.txt":         "one\n",
		"ext/scenario.env":      "repo=../shared/repo\nworkdir=work\nprefix=ex\ntools=Bash\ncompaction=optional\n",
	}
	first := filepath.Join(t.TempDir(), "scenarios")
	moved := filepath.Join(t.TempDir(), "elsewhere", "scenarios")
	writeTree(first, tree)
	writeTree(moved, tree)
	run := func(scenarios string, args ...string) (string, int) {
		t.Helper()
		cmd := exec.Command("bash", append([]string{"../../trial/lib/run.sh"}, args...)...)
		cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "TRIAL_ROOT=", "TRIAL_ANY_MODEL=", "TRIAL_SCENARIOS="+scenarios)
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	check := func(scenarios string) string {
		t.Helper()
		out, code := run(scenarios, "--check", "ext", "a", "0", "claude-haiku-5-5")
		resolved, err := filepath.EvalSymlinks(scenarios)
		if err != nil {
			t.Fatal(err)
		}
		home := regexp.MustCompile("(?m)^root=(.*)/bushi-trials/ext$")
		if code != 0 || !strings.Contains(out, "scenarios="+resolved+"\n") || !strings.Contains(out, "repo=../shared/repo\n") || !home.MatchString(out) {
			t.Errorf("--check with TRIAL_SCENARIOS=%s: exit %d, want 0 with its scenarios dir, repo and root ~/bushi-trials/ext:\n%s", scenarios, code, out)
		}
		return regexp.MustCompile("fixture=[0-9a-f]{64}\n").FindString(out)
	}
	hash := check(first)
	if hash == "" {
		t.Fatal("no fixture hash")
	}
	if got := check(moved); got != hash {
		t.Errorf("fixture hash after moving the tree: %q, want %q", got, hash)
	}
	writeTree(moved, map[string]string{"shared/repo/sub/b.txt": "changed\n"})
	if got := check(moved); got == hash {
		t.Errorf("fixture hash unchanged after the shared repo changed: %q", got)
	}

	missing := filepath.Join(t.TempDir(), "absent")
	if out, code := run(missing, "--check", "ext", "a", "0", "claude-haiku-5-5"); code != 1 || !strings.Contains(out, "TRIAL_SCENARIOS "+missing+" is not a directory") {
		t.Errorf("missing TRIAL_SCENARIOS: exit %d, output %q; want exit 1 naming it", code, out)
	}
	out, code := run(first, "--check", "ext", "BAD", "0", "claude-haiku-5-5")
	if code != 2 || !strings.HasPrefix(out, "# Usage: run.sh") || !strings.Contains(out, "TRIAL_SCENARIOS (scenarios directory") || !strings.HasSuffix(out, "could not parse as memory_scan_unparsed.\n") {
		t.Errorf("bad arguments: exit %d, want 2 and the whole usage text:\n%s", code, out)
	}
}

func TestMemoryModesWrapperChecksThroughSharedDriver(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	cmd := exec.Command("bash", scenarioDir+"/run.sh", "--check", "a", "0", "claude-haiku-5-5")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "TRIAL_ROOT=", "TRIAL_ANY_MODEL=", "TRIAL_SCENARIOS=")
	out, err := cmd.CombinedOutput()
	for _, want := range []string{"scenario=memory-modes\n", "repo=repo\n", "workdir=tally\n", "prefix=mm\n", "seed=seed.sh\n", "compaction=required\n", "answers=^half-up$\n", "drops=bank-export-2.csv bank-export.csv\n", "turns=11\n"} {
		if err != nil || !strings.Contains(string(out), want) {
			t.Errorf("wrapper --check: err %v, lacks %q:\n%s", err, want, out)
		}
	}
}

// Claude Code loads memory files from every directory above the work copy, so a trial root under $HOME picks
// up the user's own ~/.claude/CLAUDE.md; the driver excludes the ones above the root, and only memory files.
func TestRunShCheckExcludesAncestorMemory(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not found")
	}
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for f, body := range map[string]string{
		"CLAUDE.md": "x", "AGENTS.md": "x", ".claude/CLAUDE.md": "x", ".claude/rules/a.md": "x", "README.md": "x",
		"mid/CLAUDE.local.md": "x", "mid/notes/CLAUDE.md": "x",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(top, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(top, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "../../trial/lib/run.sh", "--check", "memory-modes", "a", "0", "claude-haiku-5-5")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "TRIAL_ROOT="+filepath.Join(top, "mid", "root"), "TRIAL_ANY_MODEL=", "TRIAL_SCENARIOS=")
	out, err := cmd.CombinedOutput()
	m := regexp.MustCompile("(?m)^settings=(.*)$").FindSubmatch(out)
	if err != nil || m == nil {
		t.Fatalf("--check: err %v, no settings line:\n%s", err, out)
	}
	var settings struct {
		ClaudeMdExcludes []string `json:"claudeMdExcludes"`
	}
	if err := json.Unmarshal(m[1], &settings); err != nil {
		t.Fatalf("settings %s: %v", m[1], err)
	}
	want := []string{
		filepath.Join(top, "mid", "CLAUDE.local.md"),
		filepath.Join(top, "CLAUDE.md"), filepath.Join(top, "AGENTS.md"), filepath.Join(top, ".claude", "CLAUDE.md"),
		filepath.Join(top, ".claude", "rules") + "/**",
	}
	if !slices.Equal(settings.ClaudeMdExcludes, want) {
		t.Errorf("claudeMdExcludes %q, want %q", settings.ClaudeMdExcludes, want)
	}
}

// The driver reads every transcript as lines; one claude left unfinished must neither swallow the next file's
// first line nor pass for proof that nothing above the work copy loaded.
func TestRunShScanMemory(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not found")
	}
	dir := t.TempDir()
	work, config := filepath.Join(dir, "work"), filepath.Join(dir, "config")
	instructions := func(paths ...string) string {
		var files []string
		for _, p := range paths {
			files = append(files, `{"path":"`+p+`","type":"Project"}`)
		}
		return `{"type":"attachment","attachment":{"type":"instructions","files":[` + strings.Join(files, ",") + `]}}`
	}
	fragment := `{"type":"user","message":{"cont`
	for _, c := range []struct {
		name, main, sub, want string
	}{
		{"fragment before another file", instructions(work+"/CLAUDE.md") + "\n" + fragment, instructions("/h/.claude/CLAUDE.md", config+"/CLAUDE.md") + "\n", `{"files":["/h/.claude/CLAUDE.md"],"unparsed":1}`},
		{"fragment in the last file", instructions("/h/AGENTS.md") + "\n", fragment, `{"files":["/h/AGENTS.md"],"unparsed":1}`},
		{"clean", instructions(work+"/CLAUDE.md") + "\n\n", instructions(config+"/CLAUDE.md") + "\n", `{"files":[],"unparsed":0}`},
	} {
		main, sub := filepath.Join(dir, "main.jsonl"), filepath.Join(dir, "sub.jsonl")
		for f, body := range map[string]string{main: c.main, sub: c.sub} {
			if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := exec.Command("bash", "../../trial/lib/run.sh", "--scan-memory", work, config, main, sub).CombinedOutput()
		if err != nil || string(out) != c.want+"\n" {
			t.Errorf("%s: err %v, output %q, want %q", c.name, err, out, c.want)
		}
	}
}

// hc can leave the status working after a turn ends, as when a Bash call moved to the background; the driver
// then reads the turn's end from the session transcript, and only from the main transcript of that work copy. A turn
// claude starts itself when a background task finishes writes its own turn_duration, so only one after the user
// record of the prompt the driver sent, past the lines the transcript held before the send, ends that turn.
func TestRunShTurnEnds(t *testing.T) {
	dir := t.TempDir()
	work, config := filepath.Join(dir, "work"), filepath.Join(dir, "config")
	turnEnds := func(from int, text string) string {
		t.Helper()
		out, _ := exec.Command("bash", "../../trial/lib/run.sh", "--turn-ends", work, config, strconv.Itoa(from), text).CombinedOutput()
		return string(out)
	}
	if got := turnEnds(0, "turn one"); got != "0\n" {
		t.Errorf("no transcript yet: %q, want 0", got)
	}
	user := func(content string) string {
		return `{"type":"user","cwd":"` + work + `","message":{"role":"user","content":` + content + `}}`
	}
	end := `{"type":"system","subtype":"turn_duration","durationMs":1200,"cwd":"` + work + `"}`
	attachment := `{"type":"attachment","cwd":"` + work + `","attachment":{"subtype":"turn_duration"}}`
	notification := user(`"<task-notification><task-id>b1</task-id><status>completed</status></task-notification>"`)
	main := filepath.Join(config, "projects", "p", "s.jsonl")
	write := func(f, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Five lines precede the second prompt: its turn has not ended though the transcript holds two turn ends.
	sent := user(`"turn one"`) + "\n" + attachment + "\n" + end + "\n" + notification + "\n" + end + "\n"
	write(main, sent+user(`"turn two"`)+"\n"+`{"type":"system","subt`)
	write(filepath.Join(config, "projects", "p", "s", "subagents", "agent-1.jsonl"), user(`"turn two"`)+"\n"+end+"\n")
	other := strings.ReplaceAll(user(`"turn two"`)+"\n"+end+"\n", work, work+"-other")
	write(filepath.Join(config, "projects", "q", "o.jsonl"), other)
	for _, c := range []struct {
		name string
		from int
		text string
		want string
	}{
		{"after a self-started turn", 5, "turn two", "0\n"},
		{"first turn", 0, "turn one", "2\n"},
		{"prompt not in the transcript yet", 5, "turn three", "0\n"},
	} {
		if got := turnEnds(c.from, c.text); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	write(main, sent+user(`"turn two"`)+"\n"+end+"\n"+user(`[{"type":"text","text":"turn three"}]`)+"\n"+notification+"\n"+end+"\n")
	for _, c := range []struct {
		from int
		text string
		want string
	}{
		{5, "turn two", "2\n"},
		{7, "turn three", "1\n"},
		{9, "turn three", "0\n"},
	} {
		if got := turnEnds(c.from, c.text); got != c.want {
			t.Errorf("--turn-ends from %d %q: %q, want %q", c.from, c.text, got, c.want)
		}
	}
}

// claude runs an Agent call in the background: its tool result only says the agent launched, the turn records its end
// at once, and the subagent's report comes back later as a message that starts a turn of its own. The driver's turn
// ends only once every agent launched after the prompt has handed back and a turn end follows the last hand-back.
func TestRunShTurnEndsWaitsForAgentHandBack(t *testing.T) {
	dir := t.TempDir()
	work, config := filepath.Join(dir, "work"), filepath.Join(dir, "config")
	main := filepath.Join(config, "projects", "p", "s.jsonl")
	if err := os.MkdirAll(filepath.Dir(main), 0o755); err != nil {
		t.Fatal(err)
	}
	user := func(content string) string {
		return `{"type":"user","cwd":"` + work + `","message":{"role":"user","content":` + content + `}}` + "\n"
	}
	end := `{"type":"system","subtype":"turn_duration","durationMs":1200,"cwd":"` + work + `"}` + "\n"
	launched := func(id string) string {
		return user(`[{"type":"tool_result","tool_use_id":"t-` + id + `","content":[{"type":"text","text":"Async agent launched successfully.\nagentId: ` + id + ` (internal ID)\nThe agent is working in the background."}]}]`)
	}
	handBack := func(id string) string {
		return user(`"Another Claude session sent a message:\n<agent-message from=\"` + id + `\">\n[Subagent hand-back] The map.\n</agent-message>"`)
	}
	run := func(mode, text string) string {
		t.Helper()
		out, _ := exec.Command("bash", "../../trial/lib/run.sh", mode, work, config, "0", text).CombinedOutput()
		return string(out)
	}
	// Two results in one record: claude can return parallel Agent calls together.
	both := strings.Replace(launched("a1"), `]}}`, `,{"type":"tool_result","tool_use_id":"t-a2","content":[{"type":"text","text":"Async agent launched successfully.\nagentId: a2 (internal ID)"}]}]}}`, 1)
	lines := user(`"map it"`) + both + end
	for _, c := range []struct {
		name, add, want string
	}{
		{"both agents still running", "", "0\n"},
		{"one agent handed back", handBack("a1") + end, "0\n"},
		{"the last hand-back's turn still running", handBack("a2"), "0\n"},
		{"the turn after the last hand-back ended", end, "1\n"},
	} {
		lines += c.add
		if err := os.WriteFile(main, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := run("--turn-ends", "map it"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The driver ends a turn whose status went idle once no agent launched after its prompt still runs. A slash command
// such as /compact never appears as a user record nor records a turn end, so all its numbers are 0.
func TestRunShTurnState(t *testing.T) {
	dir := t.TempDir()
	work, config := filepath.Join(dir, "work"), filepath.Join(dir, "config")
	main := filepath.Join(config, "projects", "p", "s.jsonl")
	if err := os.MkdirAll(filepath.Dir(main), 0o755); err != nil {
		t.Fatal(err)
	}
	user := func(content string) string {
		return `{"type":"user","cwd":"` + work + `","message":{"role":"user","content":` + content + `}}` + "\n"
	}
	lines := user(`"map it"`) + user(`[{"type":"tool_result","tool_use_id":"t","content":"Async agent launched successfully.\nagentId: a1 (internal ID)"}]`)
	if err := os.WriteFile(main, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	state := func(text string) string {
		t.Helper()
		out, _ := exec.Command("bash", "../../trial/lib/run.sh", "--turn-state", work, config, "0", text).CombinedOutput()
		return string(out)
	}
	if got := state("map it"); got != "1 0 1\n" {
		t.Errorf("agent running: %q, want 1 0 1", got)
	}
	if got := state("/compact"); got != "0 0 0\n" {
		t.Errorf("slash command: %q, want 0 0 0", got)
	}
	lines += user(`"Another Claude session sent a message:\n<agent-message from=\"a1\">\n[Subagent hand-back] Done.\n</agent-message>"`)
	if err := os.WriteFile(main, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := state("map it"); got != "0 0 1\n" {
		t.Errorf("agent handed back: %q, want 0 0 1", got)
	}
}

// A config dir serves several runs at once, so a run keeps only its own session's denials, from the rotated copy too.
func TestRunShDenials(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not found")
	}
	config := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(filepath.Join(config, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	line := func(session, rule string) string {
		return `{"time":"2026-12-12T10:00:00Z","session":"` + session + `","event":"pre-tool-use-agent","rule":"` + rule + `","agent_type":""}` + "\n"
	}
	for f, body := range map[string]string{
		"denials.log.1": line("s1", "plan-gate") + line("s2", "launch-contradiction"),
		"denials.log":   line("s2", "launch-contradiction") + "not json\n" + line("s1", "writer-surfaces"),
	} {
		if err := os.WriteFile(filepath.Join(config, "bushi", f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("bash", "../../trial/lib/run.sh", "--denials", config, "s1").CombinedOutput()
	if want := line("s1", "plan-gate") + line("s1", "writer-surfaces"); err != nil || string(out) != want {
		t.Errorf("err %v, output %q, want %q", err, out, want)
	}
	out, err = exec.Command("bash", "../../trial/lib/run.sh", "--denials", filepath.Join(t.TempDir(), "none"), "s1").CombinedOutput()
	if err != nil || len(out) != 0 {
		t.Errorf("no ledger: err %v, output %q, want none", err, out)
	}
}

func TestTheDriverGivesClaudeTheVariablesOfTrialEnv(t *testing.T) {
	check := func(value string) (string, error) {
		cmd := exec.Command("bash", "../../trial/lib/run.sh", "--check", "memory-modes", "a", "0", "claude-haiku-5-5")
		cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "TRIAL_ROOT="+t.TempDir(), "TRIAL_SCENARIOS=", "TRIAL_ENV="+value)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := check("A_1=x B=2"); err != nil || !strings.Contains(out, "\nenv=A_1=x B=2\n") {
		t.Errorf("--check: err %v, want the variables listed:\n%s", err, out)
	}
	if out, err := check(""); err != nil || !strings.Contains(out, "\nenv=\n") {
		t.Errorf("--check without TRIAL_ENV: err %v:\n%s", err, out)
	}
	for _, bad := range []string{"A=1\nB=2", "claude", "A=1 --version", "1A=x"} {
		if out, err := check(bad); err == nil || !strings.Contains(out, "TRIAL_ENV") {
			t.Errorf("TRIAL_ENV %q: err %v, want it refused:\n%s", bad, err, out)
		}
	}
}

// hc's turn count can stay behind after a turn whose end only the transcript showed, and move during the next one, so
// the transcript decides for every prompt it holds. A slash command or a queued prompt is not in it and needs the count.
func TestRunShEndsAnIdleTurnTheTranscriptRecords(t *testing.T) {
	for _, tool := range []string{"jq", "python3", "git", "openssl", "shasum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not found")
		}
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		f := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"run.sh", "choose.py"} {
		src, err := os.ReadFile("../../trial/lib/" + name)
		if err != nil {
			t.Fatal(err)
		}
		write("src/trial/lib/"+name, string(src))
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "driver"}} {
		if out, err := exec.Command("git", append([]string{"-C", filepath.Join(dir, "src")}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write("scenarios/one/repo/a.txt", "a\n")
	write("scenarios/one/scenario.env", "repo=repo\nworkdir=demo\nprefix=dd\ntools=Bash\ncompaction=optional\n")
	write("scenarios/one/turns.txt", "turn one\nturn two\nturn three\nturn four\nturn five\n/compact\n")
	write("config/settings.json", "{}\n")
	write("config/bushi/config.json", "{}\n")
	write("config/output-styles/bushi.md", "x\n")
	write("fake/turn", "0\n")
	write("bin/go", "#!/bin/bash\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done\nprintf '#!/bin/bash\\n' >\"$out\"\nchmod +x \"$out\"\n")
	write("bin/claude", "#!/bin/bash\necho fake\n")
	write("bin/engram", "#!/bin/bash\necho '{}' >\"$2\"\n")
	write("bin/lsof", "#!/bin/bash\n")
	write("bin/sleep", "#!/bin/bash\n")
	// Turn one ends while the status stays working, and the count sees it only on turn two's first wait, before the
	// transcript holds turn two's prompt. Turn two launches an agent that hands back on the third wait. Turn three
	// waits in claude's queue, so only the count shows its end. Turn four's record precedes its end, with the count
	// already moved. Turn five never records an end. /compact only moves the count, on its third wait, after a late
	// move for the turn before on its first.
	write("bin/hc", `#!/bin/bash
user() { jq -cn --arg c "$(cat "$FAKE/cwd")" --arg t "$1" '{type: "user", cwd: $c, message: {content: $t}}' >>"$FAKE/../config/projects/p/s.jsonl"; }
end() { jq -cn --arg c "$(cat "$FAKE/cwd")" '{type: "system", subtype: "turn_duration", cwd: $c}' >>"$FAKE/../config/projects/p/s.jsonl"; }
add() { user "$1"; end; }
case $1 in
  run)
    mkdir -p "$FAKE/../config/projects/p"
    while [ $# -gt 0 ]; do [ "$1" = --cwd ] && echo "$2" >"$FAKE/cwd"; shift; done ;;
  read) printf 'Do you trust this folder?\n❯ 1. Yes, proceed\n  2. No, exit\n' ;;
  send)
    echo "$3" >>"$FAKE/sent"
    case $3 in
      "turn one") add "$3"; echo working >"$FAKE/status" ;;
      "turn two") echo idle >"$FAKE/status" ;;
      "turn three") echo 2 >"$FAKE/turn" ;;
      "turn four") user "$3"; echo 3 >"$FAKE/turn" ;;
      "turn five") user "$3"; echo 4 >"$FAKE/turn" ;;
      /exit) touch "$FAKE/exited" ;;
    esac ;;
  wait)
    last=$(tail -n 1 "$FAKE/sent")
    if [ "$last" = "turn two" ] || [ "$last" = "turn four" ] || [ "$last" = /compact ]; then
      echo >>"$FAKE/waits-${last#/}"
      case "$last $(wc -l <"$FAKE/waits-${last#/}" | tr -d ' ')" in
        "turn two 1") echo 1 >"$FAKE/turn" ;;
        "turn two 2") add "$last"; add $'Async agent launched successfully.\nagentId: a1' ;;
        "turn two 3")
          add '<agent-message from="a1">[Subagent hand-back] Done.</agent-message>'
          echo hand-back >>"$FAKE/sent" ;;
        "turn four 8") end; echo ended >>"$FAKE/sent" ;;
        "/compact 1") echo 5 >"$FAKE/turn" ;;
        "/compact 3") echo 6 >"$FAKE/turn"; echo compacted >>"$FAKE/sent" ;;
      esac
    fi ;;
  get)
    state=live; [ -e "$FAKE/exited" ] && state=exited
    echo "{\"state\":\"$state\",\"turn\":$(cat "$FAKE/turn"),\"status\":{\"state\":\"$(cat "$FAKE/status" 2>/dev/null || echo idle)\"}}" ;;
esac
`)
	cmd := exec.Command("bash", filepath.Join(dir, "src/trial/lib/run.sh"), "one", "a", "0", "claude-haiku-5-5")
	cmd.Env = append(os.Environ(), "HOME="+dir, "FAKE="+filepath.Join(dir, "fake"), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"),
		"TRIAL_SCENARIOS="+filepath.Join(dir, "scenarios"), "TRIAL_ROOT="+filepath.Join(dir, "root"),
		"TRIAL_CONFIG_DIR="+filepath.Join(dir, "config"), "TRIAL_ENV=", "TURN_TIMEOUT=60")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), " done: ") {
		t.Fatalf("err %v, want the run to finish:\n%s", err, out)
	}
	sent, err := os.ReadFile(filepath.Join(dir, "fake/sent"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "turn one\nturn two\nhand-back\nturn three\nturn four\nended\nturn five\n/compact\ncompacted\n/exit\n"; string(sent) != want {
		t.Errorf("sent %q, want %q", sent, want)
	}
	for n, want := range []bool{false, false, true, false, true, true} {
		if got := strings.Contains(string(out), fmt.Sprintf("turn %d: ended by the turn count", n+1)); got != want {
			t.Errorf("turn %d logged as ended by the count: %v, want %v", n+1, got, want)
		}
	}
}
