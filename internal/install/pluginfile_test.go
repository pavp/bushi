package install

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

const engramServer = `{"mcp":{"engram":{"command":["/b/engram","mcp"]}}}`

const openCodeConfig = "{\n  // mine\n  \"model\": \"a/b\",\n}\n"

// onOpenCode is an OpenCode directory with a config of the user's, and an engram whose setup writes the plugin
// where its environment says, as the real one does.
func onOpenCode(t *testing.T) (Options, *fakeEngram, string) {
	t.Helper()
	dir := resolved(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "opencode.jsonc"), []byte(openCodeConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := &fakeEngram{present: true, version: "3.9.0"}
	opts := withRecord(t, Options{BushiPath: "/opt/bin/bushi", Out: &bytes.Buffer{}, Adapter: opencode.Adapter{
		Dir:     dir,
		Version: func(context.Context) (string, error) { return "opencode v2.6.7", nil },
		Catalog: func() ([]content.Model, error) { return nil, nil },
	}})
	opts.Engram = fake.deps()
	run := opts.Engram.Run
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if argv[0] != "env" {
			return run(ctx, argv, timeout)
		}
		fake.calls = append(fake.calls, strings.Join(argv, " "))
		env := map[string]string{}
		for _, a := range argv[1:] {
			if name, value, ok := strings.Cut(a, "="); ok && !strings.HasPrefix(a, "-") {
				env[name] = value
			}
		}
		if !strings.HasSuffix(strings.Join(argv, " "), "/b/engram setup opencode") || env["ENGRAM_DATA_DIR"] == "" {
			return execrun.Result{}, errors.New("unexpected setup: " + strings.Join(argv, " "))
		}
		if fake.onSetup != nil {
			fake.onSetup()
			return execrun.Result{}, errors.New("engram setup opencode: exit 1")
		}
		config := filepath.Join(env["XDG_CONFIG_HOME"], "opencode")
		os.MkdirAll(filepath.Join(config, "plugins"), 0o755)
		os.WriteFile(filepath.Join(config, "tui.json"), []byte("{}"), 0o644)
		os.WriteFile(filepath.Join(config, "opencode.json"), []byte(engramServer), 0o644)
		return execrun.Result{}, os.WriteFile(filepath.Join(config, "plugins", "engram.ts"), []byte("plugin of "+fake.version), 0o644)
	}
	return opts, fake, filepath.Join(dir, "plugins", "engram.ts")
}

func setups(fake *fakeEngram) (n int) {
	for _, c := range fake.calls {
		if strings.HasSuffix(c, "setup opencode") {
			n++
		}
	}
	return n
}

func mustInstall(t *testing.T, opts Options) string {
	t.Helper()
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func missing(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func TestInstallPutsOnlyEngramsPluginInTheOpenCodeDirectory(t *testing.T) {
	t.Parallel()
	opts, fake, target := onOpenCode(t)
	dir := opts.Adapter.ConfigDir()
	opts.DryRun = true
	if out := mustInstall(t, opts); !strings.Contains(out, "create           engram.plugin                "+target) || !missing(target) || setups(fake) != 0 {
		t.Errorf("dry run: %d setups, output:\n%s", setups(fake), out)
	}
	opts.DryRun = false
	mustInstall(t, opts)
	if got := string(read(t, target)); got != "plugin of 3.9.0" {
		t.Errorf("plugin = %q", got)
	}
	if got := string(read(t, filepath.Join(dir, "opencode.jsonc"))); got != openCodeConfig {
		t.Errorf("opencode.jsonc = %q", got)
	}
	if !missing(filepath.Join(dir, "tui.json")) || !missing(filepath.Join(dir, "opencode.json")) {
		t.Error("the setup's other files reached the directory")
	}
	server := filepath.Join(dir, "bushi", "engram-server.json")
	if got := string(read(t, server)); got != engramServer {
		t.Errorf("server file = %q", got)
	}
	scratch, _, _ := strings.Cut(strings.TrimPrefix(fake.calls[len(fake.calls)-1], "env XDG_CONFIG_HOME="), " ")
	if !missing(scratch) {
		t.Errorf("%s was left behind", scratch)
	}
	mustInstall(t, opts)
	if n := setups(fake); n != 1 {
		t.Errorf("%d setups after a second install, want 1", n)
	}
	if err := os.Remove(server); err != nil {
		t.Fatal(err)
	}
	mustInstall(t, opts)
	if missing(server) {
		t.Error("install did not write the server file again")
	}
}

func TestANewerEngramRenewsThePluginBushiAdded(t *testing.T) {
	t.Parallel()
	opts, fake, target := onOpenCode(t)
	mustInstall(t, opts)
	fake.version = "3.10.0"
	mustInstall(t, opts)
	if got := string(read(t, target)); got != "plugin of 3.10.0" {
		t.Errorf("plugin = %q", got)
	}
	if err := os.WriteFile(target, []byte("changed by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake.version = "3.11.0"
	out := mustInstall(t, opts)
	if got := string(read(t, target)); got != "changed by hand" || !strings.Contains(out, "warning: "+target+" was changed by hand, so it stays as it is") {
		t.Errorf("plugin = %q, output:\n%s", got, out)
	}
}

func TestAServerFileChangedByHandStays(t *testing.T) {
	t.Parallel()
	opts, fake, target := onOpenCode(t)
	mustInstall(t, opts)
	server := filepath.Join(opts.Adapter.ConfigDir(), "bushi", "engram-server.json")
	if err := os.WriteFile(server, []byte("mine now"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake.version = "3.10.0"
	out := mustInstall(t, opts)
	if got := string(read(t, server)); got != "mine now" || !strings.Contains(out, "warning: "+server+" was changed by hand, so it stays as it is") {
		t.Errorf("server file = %q, output:\n%s", got, out)
	}
	if got := string(read(t, target)); got != "plugin of 3.10.0" {
		t.Errorf("plugin = %q", got)
	}
	opts.NoEngram = true
	if out := mustInstall(t, opts); string(read(t, server)) != "mine now" || !strings.Contains(out, "keep             engram.server") {
		t.Errorf("opted out, output:\n%s", out)
	}
}

func TestUninstallSaysAChangedServerFileGoes(t *testing.T) {
	t.Parallel()
	opts, _, _ := onOpenCode(t)
	mustInstall(t, opts)
	server := filepath.Join(opts.Adapter.ConfigDir(), "bushi", "engram-server.json")
	if err := os.WriteFile(server, []byte("mine now"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if want := "remove           engram.server                " + server + " (changed by hand)\n"; !missing(server) || !strings.Contains(out.String(), want) || strings.Contains(out.String(), "keep ") {
		t.Errorf("file there %v, want %q in:\n%s", !missing(server), want, out)
	}
}

func TestUninstallAndTheOptOutRemoveOnlyThePluginBushiAdded(t *testing.T) {
	t.Parallel()
	leave := map[string]func(Options) error{
		"uninstall": Uninstall,
		"opt-out": func(o Options) error {
			o.NoEngram = true
			return Install(o)
		},
	}
	for name, run := range leave {
		for _, tt := range []struct {
			name, before, after string
			kept                string
			line                string
		}{
			{name: "added", line: "remove           engram.plugin"},
			{name: "changed since", after: "mine now", kept: "mine now", line: "keep             engram.plugin"},
			{name: "the user's", before: "theirs", kept: "theirs"},
		} {
			t.Run(name+" "+tt.name, func(t *testing.T) {
				t.Parallel()
				opts, _, target := onOpenCode(t)
				put := func(text string) {
					if text == "" {
						return
					}
					os.MkdirAll(filepath.Dir(target), 0o755)
					if err := os.WriteFile(target, []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				put(tt.before)
				mustInstall(t, opts)
				put(tt.after)
				plan := &bytes.Buffer{}
				dry := opts
				dry.Out, dry.DryRun = plan, true
				if err := run(dry); err != nil {
					t.Fatal(err)
				}
				if tt.line != "" && !strings.Contains(plan.String(), tt.line) || tt.line == "" && strings.Contains(plan.String(), "engram.plugin") {
					t.Errorf("plan:\n%s", plan)
				}
				if err := run(opts); err != nil {
					t.Fatal(err)
				}
				if tt.after != "" && name == "opt-out" && !strings.Contains(opts.Out.(*bytes.Buffer).String(), tt.line) {
					t.Errorf("the opt-out does not name what it keeps:\n%s", opts.Out)
				}
				if tt.kept != "" {
					if got := string(read(t, target)); got != tt.kept {
						t.Errorf("plugin = %q, want %q", got, tt.kept)
					}
				} else if !missing(target) {
					t.Error("the plugin stayed")
				}
				if !missing(filepath.Join(opts.Adapter.ConfigDir(), "bushi", "engram-server.json")) {
					t.Error("the server file stayed")
				}
				if name == "uninstall" && tt.kept == "" && !missing(filepath.Dir(target)) {
					t.Error("uninstall left the plugins directory it created")
				}
				if got := string(read(t, filepath.Join(opts.Adapter.ConfigDir(), "opencode.jsonc"))); got != openCodeConfig {
					t.Errorf("opencode.jsonc = %q", got)
				}
			})
		}
	}
}

func TestRemovingEngramFromOpenCodeWaitsOnlyForAPluginThatStays(t *testing.T) {
	t.Parallel()
	for _, changed := range []bool{false, true} {
		opts, _, target := onOpenCode(t)
		mustInstall(t, opts)
		if changed {
			if err := os.WriteFile(target, []byte("mine now"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		bin := filepath.Join(t.TempDir(), "engram")
		if err := os.WriteFile(bin, []byte("binary"), 0o755); err != nil {
			t.Fatal(err)
		}
		r := loadRecord(t, opts.RecordDir)
		r.Engram.Binary = &globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: bin, Hash: manifest.HashBytes([]byte("binary"))}
		if err := globalrecord.Save(opts.RecordDir, r); err != nil {
			t.Fatal(err)
		}
		out := &bytes.Buffer{}
		opts.Out, opts.RemoveEngram = out, true
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if missing(bin) == changed || strings.Contains(out.String(), "engram stays") != changed {
			t.Errorf("changed %v: binary gone %v, output:\n%s", changed, missing(bin), out)
		}
	}
}

func TestAFailedSetupOnOpenCodeIsAWarning(t *testing.T) {
	t.Parallel()
	opts, fake, target := onOpenCode(t)
	fake.onSetup = func() {}
	out := mustInstall(t, opts)
	if !strings.Contains(out, "warning: could not add the Engram plugin (engram setup opencode: exit 1)") || !missing(target) {
		t.Errorf("output:\n%s", out)
	}
	fake.onSetup = nil
	mustInstall(t, opts)
	if missing(target) {
		t.Error("the next install did not try again")
	}
}
