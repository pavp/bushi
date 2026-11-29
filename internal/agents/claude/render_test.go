package claude

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

var update = flag.Bool("update", false, "rewrite golden files")

func defaultState(t *testing.T) content.DesiredState {
	t.Helper()
	s, err := content.Desired(content.DefaultThresholds, content.Features{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRenderGolden(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg", ClaudeJSON: "/cfg/.claude.json"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	type view struct {
		ID, Kind, File, Match, Hash, OnForeign string
		JSONPath                               []string
		Content                                string
	}
	var views []view
	for _, d := range got {
		content := string(d.Content)
		if d.Kind == manifest.KindFile {
			content = ""
		}
		views = append(views, view{d.ID, string(d.Kind), d.File, d.Match, d.Hash, string(d.OnForeign), d.JSONPath, content})
	}
	data, _ := json.MarshalIndent(views, "", "  ")
	golden := filepath.Join("testdata", "render.golden")
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(golden, data, 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(want) {
		t.Errorf("render differs from %s; run go test -update and review the diff\n%s", golden, data)
	}
}

func TestRenderOrdersOwnedFilesBeforeSettings(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	seenJSON := false
	for _, d := range got {
		if d.Kind == manifest.KindFile && seenJSON {
			t.Errorf("file %s rendered after a settings entry", d.ID)
		}
		if d.Kind != manifest.KindFile {
			seenJSON = true
		}
	}
}

func TestRenderPlacesSkillsAfterAgentsWithTheEntryLast(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	var skillFiles []string
	seenSkill := false
	for _, d := range got {
		switch {
		case strings.HasPrefix(d.ID, "skill."):
			seenSkill = true
			skillFiles = append(skillFiles, d.File)
		case strings.HasPrefix(d.ID, "agent.") && seenSkill:
			t.Errorf("agent %s rendered after a skill", d.ID)
		}
	}
	for _, want := range []string{"/cfg/skills/bushi-slice-plan/SKILL.md", "/cfg/skills/bushi-slice-diff/references/slicing-details.md", "/cfg/skills/bushi-work-unit-commits/SKILL.md"} {
		if !slices.Contains(skillFiles, want) {
			t.Errorf("render lacks %s; got %v", want, skillFiles)
		}
	}
	for i, f := range skillFiles {
		dir := filepath.Dir(f)
		if filepath.Base(f) != "SKILL.md" && filepath.Base(dir) == "references" {
			dir = filepath.Dir(dir)
		}
		for _, later := range skillFiles[i+1:] {
			if filepath.Base(f) == "SKILL.md" && strings.HasPrefix(later, dir+"/") {
				t.Errorf("%s rendered after its skill's SKILL.md", later)
			}
		}
	}
}

var specAskRules = []string{
	"Bash(git push *)", "Bash(git -C * push *)",
	"Bash(git reset --hard *)", "Bash(git -C * reset --hard *)",
	"Bash(git clean *)", "Bash(git -C * clean *)",
	"Bash(git branch -D *)", "Bash(git -C * branch -D *)",
	"Bash(git checkout -- *)", "Bash(git restore *)",
	"Bash(gh pr create *)", "Bash(gh pr merge *)",
	"Bash(ssh *)", "Bash(scp *)", "Bash(sftp *)", "Bash(rsync *)",
}

func TestRenderAddsEveryGuardAsAnAskRule(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, d := range got {
		if strings.Join(d.JSONPath, ".") != "permissions.ask" {
			continue
		}
		var rule string
		if err := json.Unmarshal(d.Content, &rule); err != nil {
			t.Fatalf("%s: %v", d.ID, err)
		}
		if d.Kind != manifest.KindJSONElement || d.Match != rule || d.File != "/cfg/settings.json" || d.OnForeign != "" {
			t.Errorf("%s: kind %s match %q file %s foreign %q", d.ID, d.Kind, d.Match, d.File, d.OnForeign)
		}
		rules = append(rules, rule)
	}
	if !slices.Equal(rules, specAskRules) {
		t.Errorf("ask rules = %v\nwant %v", rules, specAskRules)
	}
}

func TestRenderAddsContext7AsAUserScopeHTTPServer(t *testing.T) {
	root := Root{Dir: "/cfg", ClaudeJSON: "/home/.claude.json"}
	got, err := Render(root, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, d := range got {
		if d.ID != "claude.mcpServers.context7" {
			continue
		}
		found = true
		if d.Kind != manifest.KindJSON || d.File != "/home/.claude.json" || strings.Join(d.JSONPath, ".") != "mcpServers.context7" || d.OnForeign != "" {
			t.Errorf("entry = %+v", d.Entry)
		}
		if string(d.Content) != `{"type":"http","url":"https://mcp.context7.com/mcp"}` {
			t.Errorf("content = %s", d.Content)
		}
	}
	if !found {
		t.Fatal("no context7 entry rendered")
	}
	off, err := content.Desired(content.DefaultThresholds, content.Features{NoDocsLookup: true})
	if err != nil {
		t.Fatal(err)
	}
	got, _ = Render(root, off, "/opt/bin/bushi")
	for _, d := range got {
		if d.File == root.ClaudeJSON {
			t.Errorf("opted out, yet rendered %s", d.ID)
		}
	}
}

var baseDenyRules = []string{
	"Bash(rm -rf /)", "Bash(sudo rm -rf /)", "Bash(rm -rf ~)", "Bash(sudo rm -rf ~)",
	"Read(.env)", "Edit(.env)", "Read(.env.*)", "Edit(.env.*)",
	"Read(~/.ssh/**)", "Edit(~/.ssh/**)", "Read(~/.credentials/**)", "Edit(~/.credentials/**)",
	"Read(~/Library/Keychains/**)", "Edit(~/Library/Keychains/**)", "Read(~/.aws/credentials)", "Edit(~/.aws/credentials)",
	"Read(~/.config/gh/hosts.yml)", "Edit(~/.config/gh/hosts.yml)", "Read(**/*.pem)", "Edit(**/*.pem)",
	"Read(**/*.key)", "Edit(**/*.key)", "Read(**/secrets/*)", "Edit(**/secrets/*)",
}

func TestRenderSeedsTheBaseDenyRulesOnlyWithoutADenyList(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, d := range got {
		if strings.Join(d.JSONPath, ".") != "permissions.deny" {
			continue
		}
		var rule string
		if err := json.Unmarshal(d.Content, &rule); err != nil {
			t.Fatalf("%s: %v", d.ID, err)
		}
		rules = append(rules, rule)
		if d.Kind != manifest.KindJSONElement || d.Match != rule || d.SeedIf == nil {
			t.Fatalf("%s: kind %s match %q seed %v", d.ID, d.Kind, d.Match, d.SeedIf != nil)
		}
		for _, tt := range []struct {
			doc  string
			want bool
		}{
			{`{}`, true},
			{`{"permissions":{"allow":["Bash(ls)"]}}`, true},
			{`{"permissions":{"deny":[]}}`, false},
			{`{"permissions":{"deny":["Read(./x)"]}}`, false},
		} {
			if got := d.SeedIf([]byte(tt.doc)); got != tt.want {
				t.Errorf("%s seeds into %s = %v, want %v", d.ID, tt.doc, got, tt.want)
			}
		}
	}
	if !slices.Equal(rules, baseDenyRules) {
		t.Errorf("deny rules = %v\nwant %v", rules, baseDenyRules)
	}
	for _, deny := range rules {
		for _, ask := range specAskRules {
			if strings.HasPrefix(deny, strings.TrimSuffix(ask, " *)")) {
				t.Errorf("deny %s overlaps ask %s; deny wins and would block instead of asking", deny, ask)
			}
		}
	}
}

// The commit and publish checks (S5, S10) and the launch guard (S9) are the only PreToolUse hooks; guards
// stay ask rules.
func TestRenderNeverSetsThePermissionModeOrAPreToolUseHookBesidesTheCommitChecksAndTheLaunchGuard(t *testing.T) {
	got, _ := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	var pre []string
	for _, d := range got {
		switch p := strings.Join(d.JSONPath, "."); p {
		case "permissions.defaultMode":
			t.Errorf("%s renders %s", d.ID, p)
		case "hooks.PreToolUse":
			pre = append(pre, d.ID+" "+string(d.Content))
		}
	}
	want := []string{
		`settings.hooks.PreToolUse.Bash {"hooks":[{"command":"/opt/bin/bushi hook pre-tool-use-bash","if":"Bash(git *)","timeout":5,"type":"command"},{"command":"/opt/bin/bushi hook pre-tool-use-bash","if":"Bash(gh pr create*)","timeout":5,"type":"command"},{"command":"/opt/bin/bushi hook pre-tool-use-bash","if":"Bash(env *)","timeout":5,"type":"command"},{"command":"/opt/bin/bushi hook pre-tool-use-bash","if":"Bash(command *)","timeout":5,"type":"command"},{"command":"/opt/bin/bushi hook pre-tool-use-bash","if":"Bash(bash *)","timeout":5,"type":"command"},{"command":"/opt/bin/bushi hook pre-tool-use-bash","if":"Bash(sh *)","timeout":5,"type":"command"},{"command":"/opt/bin/bushi hook pre-tool-use-bash","if":"Bash(zsh *)","timeout":5,"type":"command"}],"matcher":"Bash"}`,
		`settings.hooks.PreToolUse.Agent {"hooks":[{"command":"/opt/bin/bushi hook pre-tool-use-agent","timeout":5,"type":"command"}],"matcher":"Agent"}`,
	}
	if !slices.Equal(pre, want) {
		t.Errorf("PreToolUse entries = %v\nwant %v", pre, want)
	}
}

func TestThePermissionModeReplacesTheUsersValueAndKeepsItForUninstall(t *testing.T) {
	d, err := Adapter{Root: Root{Dir: "/cfg"}}.PermissionMode("bypassPermissions")
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := manifest.HashJSON([]byte(`"bypassPermissions"`))
	want := manifest.Entry{ID: "settings.permissions.defaultMode", Kind: manifest.KindJSON, File: "/cfg/settings.json", JSONPath: []string{"permissions", "defaultMode"}, Hash: hash}
	if d.ID != want.ID || d.Kind != want.Kind || d.File != want.File || !slices.Equal(d.JSONPath, want.JSONPath) || d.Hash != want.Hash || string(d.Content) != `"bypassPermissions"` || d.OnForeign != plan.OverwritePrevious {
		t.Errorf("PermissionMode = %+v %s %q", d.Entry, d.Content, d.OnForeign)
	}
	if want := []string{"default", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"}; !slices.Equal(PermissionModes, want) {
		t.Errorf("PermissionModes = %v, want %v", PermissionModes, want)
	}
}

func TestRenderHashesMatchContent(t *testing.T) {
	got, _ := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	for _, d := range got {
		want := manifest.HashBytes(d.Content)
		if d.Kind != manifest.KindFile {
			want, _ = manifest.HashJSON(d.Content)
		}
		if d.Hash != want {
			t.Errorf("%s: hash does not match its content", d.ID)
		}
	}
}

func TestRenderIsDeterministic(t *testing.T) {
	a, _ := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	b, _ := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Error("two renders differ")
	}
}
