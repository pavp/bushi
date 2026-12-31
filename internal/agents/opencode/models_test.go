package opencode

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func TestReadModelsAsksOpenCodeForThisDirectorysModels(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	asked := filepath.Join(bin, "asked")
	put(t, filepath.Join(bin, "opencode"), `#!/bin/sh
echo "$*" >> "`+asked+`"
[ "$1" = models ] && exit 0
echo '{"location":{},"data":[
{"id":"b","name":"Zed B 5.6","providerID":"zed","type":"chat","enabled":true,"variants":[{"id":"none"},{"id":"high"}]},
{"id":"x/y","providerID":"acme","type":"chat","enabled":true},
{"id":"own","providerID":"loop","enabled":true,"variants":[{"id":"turbo"}]},
{"id":"off","providerID":"acme","type":"chat","enabled":false},
{"id":"draw","providerID":"acme","type":"image","enabled":true},
{"id":"a","providerID":"zed","type":"chat","enabled":true,"variants":[]}]}'
`)
	if err := os.Chmod(filepath.Join(bin, "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	got, err := ReadModels(context.Background(), dir+"/a b")
	want := []content.Model{{ID: "acme/x/y", EffortOptional: true}, {ID: "loop/own", Efforts: []string{"turbo"}, EffortOptional: true}, {ID: "zed/a", EffortOptional: true}, {ID: "zed/b", Name: "Zed B 5.6", Efforts: []string{"none", "high"}, EffortOptional: true}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ReadModels = %+v, %v; want %+v", got, err, want)
	}
	data, _ := os.ReadFile(asked)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || lines[0] != "models" || !strings.HasPrefix(lines[1], "api get /api/model?location%5Bdirectory%5D=") || !strings.HasSuffix(lines[1], "a+b") {
		t.Errorf("opencode was asked %q; want models, which waits for the providers, then the list of the directory", lines)
	}
}

func TestReadModelsNamesTheRealDirectoryOfALink(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	put(t, filepath.Join(bin, "opencode"), `#!/bin/sh
echo "$*" >> "`+filepath.Join(bin, "asked")+`"
echo '{"data":[{"id":"x","providerID":"acme","enabled":true}]}'
`)
	if err := os.Chmod(filepath.Join(bin, "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	link := filepath.Join(bin, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadModels(context.Background(), link); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if asked, _ := os.ReadFile(filepath.Join(bin, "asked")); !strings.HasSuffix(strings.TrimSpace(string(asked)), url.QueryEscape(real)) {
		t.Errorf("opencode was asked %q; want the list of %s", asked, real)
	}
}

func TestReadModelsFailsWithoutAList(t *testing.T) {
	for name, body := range map[string]string{"no list": "echo '{\"data\":[]}'", "no JSON": "echo hello", "an error": "exit 1"} {
		bin := t.TempDir()
		put(t, filepath.Join(bin, "opencode"), "#!/bin/sh\n"+body+"\n")
		if err := os.Chmod(filepath.Join(bin, "opencode"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		if got, err := ReadModels(context.Background(), "/"); err == nil {
			t.Errorf("%s: ReadModels = %+v, want an error", name, got)
		}
	}
}

func TestModelsIsEmptyWhenTheListCannotBeRead(t *testing.T) {
	a := Adapter{Catalog: func() ([]content.Model, error) { return nil, errors.New("no service") }}
	if got := a.Models(); len(got) != 0 {
		t.Errorf("Models = %+v", got)
	}
}

func TestCheckOverrideTakesOnlyWhatAnAgentFileCanSay(t *testing.T) {
	for _, tt := range []struct{ agent, model, effort, want string }{
		{"bushi-writer", "opencode/big-pickle", "", ""},
		{"bushi-writer", "acme/x/y", "minimal", ""},
		{"bushi-writer", "sonnet", "high", "provider/model"},
		{"bushi-writer", "/sonnet", "", "provider/model"},
		{"bushi-writer", "acme/", "", "provider/model"},
		{"bushi-writer", "", "high", "needs a model"},
		{"general", "acme/x", "minimal", ""},
		{"general", "", "high", "needs a model"},
		{"general-purpose", "acme/x", "", "Claude Code"},
	} {
		err := Adapter{}.CheckOverride(tt.agent, tt.model, tt.effort)
		if (err == nil) != (tt.want == "") || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("CheckOverride(%q, %q, %q) = %v, want %q", tt.agent, tt.model, tt.effort, err, tt.want)
		}
	}
}

func TestRenderWritesAnAgentsModelAndEffort(t *testing.T) {
	state := desiredState(t, Adapter{}.Features())
	for i := range state.Agents {
		switch state.Agents[i].Name {
		case "bushi-writer":
			state.Agents[i].Model, state.Agents[i].Effort = "acme/x", "max"
		case "bushi-explorer":
			state.Agents[i].Model = "acme/y"
		}
	}
	got := render(t, state)
	for name, want := range map[string]string{"bushi-writer": "\nmodel: acme/x#max\n", "bushi-explorer": "\nmodel: acme/y\n"} {
		if front, _ := agentParts(t, got, name); !strings.Contains(front, want) {
			t.Errorf("%s lacks %q:\n%s", name, want, front)
		}
	}
	if front, _ := agentParts(t, got, "bushi-verifier"); strings.Contains(front, "model:") {
		t.Errorf("the verifier has a model without an override:\n%s", front)
	}
}
