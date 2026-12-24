package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/hooklog"
)

// setLevel sets every rule in rules to level in the config file of dir.
func setLevel(t *testing.T, dir, level string, rules ...rule) {
	t.Helper()
	controls := map[string]string{}
	for _, r := range rules {
		controls[string(r)] = level
	}
	raw, err := json.Marshal(config.Config{Schema: config.SchemaVersion, Controls: controls})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(config.Path(dir)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(dir), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func refusedCall(out string) bool {
	return strings.Contains(out, `"permissionDecision":"deny"`) || strings.Contains(out, `"decision":"block"`)
}

func TestAControlAtNoticeLetsTheCallRunAndSaysWhy(t *testing.T) {
	for _, tc := range denyCases {
		t.Run(tc.event+" "+string(tc.rules[0]), func(t *testing.T) {
			dir, deny, _ := tc.setup(t)
			setLevel(t, dir, "notice", tc.rules...)
			out := hookText(t, tc.hook, deny)
			if out == "" || refusedCall(out) {
				t.Fatalf("output = %q; want a notice that refuses nothing", out)
			}
			var got []rule
			for _, d := range ledger(t, dir) {
				got = append(got, rule(d.Rule))
				if !d.Notice {
					t.Errorf("entry %+v is recorded as enforced", d)
				}
			}
			if !slices.Equal(got, tc.rules) {
				t.Errorf("ledger rules = %v; want %v", got, tc.rules)
			}
		})
	}
}

func TestAControlThatIsOffSaysNothing(t *testing.T) {
	for _, tc := range denyCases {
		t.Run(tc.event+" "+string(tc.rules[0]), func(t *testing.T) {
			dir, deny, _ := tc.setup(t)
			setLevel(t, dir, "off", tc.rules...)
			if out := hookText(t, tc.hook, deny); refusedCall(out) {
				t.Errorf("refused with every rule off: %s", out)
			}
			if _, err := os.Stat(hooklog.DenialsPath(dir)); !os.IsNotExist(err) {
				t.Errorf("a control that is off wrote the ledger: %+v", ledger(t, dir))
			}
		})
	}
}

func TestEveryRuleHasALevelToSet(t *testing.T) {
	src, err := os.ReadFile("deny.go")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range regexp.MustCompile(`(?m)^\trule\w+\s+rule = "([a-z-]+)"$`).FindAllStringSubmatch(string(src), -1) {
		ids = append(ids, m[1])
	}
	slices.Sort(ids)
	if !slices.Equal(ids, config.ControlRules) {
		t.Errorf("rules in deny.go = %v; config.ControlRules = %v", ids, config.ControlRules)
	}
}

func TestANoticeNeverHidesARefusal(t *testing.T) {
	dir := withBushiConfig(t)
	setLevel(t, dir, "notice", ruleCommitSubject)
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "creds.txt", "key = "+"AKIA"+"IOSFODNN7ABCDEFG\n")
	out := hookText(t, PreToolUseBash, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": `echo "Risk: none" && git commit -m "Update stuff"`}})
	if !refusedCall(out) || !strings.Contains(out, "AWS access key at creds.txt:1") || strings.Contains(out, "Conventional Commit") {
		t.Errorf("output = %s; want a refusal for the secret alone", out)
	}
	if ds := ledger(t, dir); len(ds) != 1 || ds[0].Rule != string(ruleCommitSecrets) || ds[0].Notice {
		t.Errorf("ledger = %+v; want one enforced commit-secrets line", ds)
	}
}

func TestSecretsFollowTheirLevel(t *testing.T) {
	dir := withBushiConfig(t)
	setLevel(t, dir, "notice", ruleCommitSecrets)
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "creds.txt", "key = "+"AKIA"+"IOSFODNN7ABCDEFG\n")
	out := hookText(t, PreToolUseBash, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": `echo "Risk: none" && git commit -m "feat: add creds"`}})
	if refusedCall(out) || !strings.Contains(out, "AWS access key at creds.txt:1") {
		t.Errorf("output = %s; want a notice that names the secret", out)
	}
}

func TestAnUnreadableConfigKeepsTheDefaultLevels(t *testing.T) {
	dir := withBushiConfig(t)
	setLevel(t, dir, "warn", ruleCommitSubject)
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	out := hookText(t, PreToolUseBash, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": `echo "Risk: none" && git commit -m "Update stuff"`}})
	if !refusedCall(out) || !strings.Contains(out, "Conventional Commit") {
		t.Errorf("output = %s; want the default refusal", out)
	}
}
