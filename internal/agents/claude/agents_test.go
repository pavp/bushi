package claude

import (
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func frontmatter(t *testing.T, doc string) map[string]string {
	t.Helper()
	parts := strings.SplitN(doc, "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		t.Fatalf("no frontmatter:\n%s", doc)
	}
	keys := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(parts[1]), "\n") {
		k, v, _ := strings.Cut(line, ": ")
		keys[k] = v
	}
	return keys
}

func TestAgentFrontmatterKeys(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		"bushi-writer.md":      {"name": "bushi-writer", "disallowedTools": "Agent"},
		"bushi-explorer.md":    {"name": "bushi-explorer", "tools": "Read, Glob, Grep, Bash", "maxTurns": "150"},
		"bushi-verifier.md":    {"name": "bushi-verifier", "tools": "Read, Glob, Grep, Bash"},
		"bushi-reviewer.md":    {"name": "bushi-reviewer", "tools": "Read, Glob, Grep, Bash, Agent, TaskStop", "omitClaudeMd": "true"},
		"bushi-review-lens.md": {"name": "bushi-review-lens", "tools": "Read, Glob, Grep, Bash", "omitClaudeMd": "true"},
	}
	for _, d := range got {
		w, ok := want[filepath.Base(d.File)]
		if !ok {
			continue
		}
		delete(want, filepath.Base(d.File))
		keys := frontmatter(t, string(d.Content))
		var names []string
		for k := range keys {
			names = append(names, k)
		}
		sort.Strings(names)
		wantNames := []string{"description"}
		for k := range w {
			wantNames = append(wantNames, k)
		}
		sort.Strings(wantNames)
		if !reflect.DeepEqual(names, wantNames) {
			t.Errorf("%s frontmatter keys = %v, want %v", d.File, names, wantNames)
		}
		for k, v := range w {
			if keys[k] != v {
				t.Errorf("%s %s = %q, want %q", d.File, k, keys[k], v)
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("agents not rendered: %v", want)
	}
}
