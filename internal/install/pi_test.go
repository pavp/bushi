package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/manifest"

	"github.com/pavp/bushi/internal/agents/pi"
)

type setuplessAdapter struct{ pi.Adapter }

func (setuplessAdapter) EngramSetup(string) []string      { return nil }
func (setuplessAdapter) Companions() []manifest.Companion { return nil }

func TestARuntimeWithoutAnEngramSetupRunsNoEngramStep(t *testing.T) {
	var calls [][]string
	opts := Options{
		Adapter:   setuplessAdapter{pi.Adapter{Dir: t.TempDir(), Version: func(context.Context) (string, error) { return pi.MinVersion, nil }}},
		BushiPath: "/opt/bin/bushi",
		Out:       &bytes.Buffer{},
		RecordDir: filepath.Join(t.TempDir(), "record"),
		Engram: engram.Deps{
			Run: func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
				calls = append(calls, argv)
				return execrun.Result{Stdout: []byte("engram 3.8.0\n")}, nil
			},
			LookPath: func(string) (string, error) { return "/usr/local/bin/engram", nil },
		},
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Errorf("install ran engram steps for a runtime with no Engram setup: %q", calls)
	}
}

func TestAPiInstallAddsThePackageBesideTheUsersAndUninstallRestoresThem(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	original := `{"defaultProvider": "claude-bridge", "packages": ["npm:pi-claude-bridge@0.13.3"]}`
	if err := os.WriteFile(settings, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Adapter:   pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
		BushiPath: "/opt/bin/bushi",
		Out:       &bytes.Buffer{},
		RecordDir: filepath.Join(t.TempDir(), "record"),
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	var got struct {
		DefaultProvider string   `json:"defaultProvider"`
		Packages        []string `json:"packages"`
	}
	data, _ := os.ReadFile(settings)
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.DefaultProvider != "claude-bridge" || len(got.Packages) != 2 || got.Packages[0] != "npm:pi-claude-bridge@0.13.3" || got.Packages[1] != pi.PackageSource {
		t.Fatalf("settings after install = %s", data)
	}
	for _, f := range []string{"package.json", filepath.Join("skills", "bushi-evidence", "SKILL.md")} {
		if _, err := os.Stat(filepath.Join(dir, "bushi", "package", f)); err != nil {
			t.Errorf("package file %s: %v", f, err)
		}
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(settings)
	got.Packages = nil
	if err := json.Unmarshal(data, &got); err != nil || len(got.Packages) != 1 || got.Packages[0] != "npm:pi-claude-bridge@0.13.3" || got.DefaultProvider != "claude-bridge" {
		t.Errorf("settings after uninstall = %s (%v)", data, err)
	}
	if out := opts.Out.(*bytes.Buffer).String(); !strings.Contains(out, "Restart running Pi sessions so they drop Bushi's settings and instructions.") || strings.Contains(out, "Claude Code") {
		t.Errorf("uninstall output:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "bushi")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("uninstall left the package directory (%v)", err)
	}
}

func TestAPiInstallAddsContext7BesideTheUsersServersAndUninstallRestoresThem(t *testing.T) {
	const context7 = "https://mcp.context7.com/mcp"
	for _, tc := range []struct{ name, original, wantURL, wantExposure string }{
		{"other server", `{"mcpServers": {"mine": {"command": "mine-mcp"}}}`, context7, "direct"},
		{"the user's own context7", `{"mcpServers": {"mine": {"command": "mine-mcp"}, "context7": {"url": "https://proxy.example/mcp"}}}`, "https://proxy.example/mcp", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			mcp := filepath.Join(dir, "mcp.json")
			if err := os.WriteFile(mcp, []byte(tc.original), 0o644); err != nil {
				t.Fatal(err)
			}
			opts := Options{
				Adapter:   pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
				BushiPath: "/opt/bin/bushi",
				Out:       &bytes.Buffer{},
				RecordDir: filepath.Join(t.TempDir(), "record"),
			}
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			type servers struct {
				MCPServers map[string]struct{ Command, URL, Exposure string } `json:"mcpServers"`
			}
			var got servers
			data, _ := os.ReadFile(mcp)
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if s := got.MCPServers["context7"]; s.URL != tc.wantURL || s.Exposure != tc.wantExposure || got.MCPServers["mine"].Command != "mine-mcp" {
				t.Errorf("mcp.json after install = %s", data)
			}
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			var before, after any
			data, _ = os.ReadFile(mcp)
			if err := json.Unmarshal(data, &after); err != nil {
				t.Fatal(err)
			}
			json.Unmarshal([]byte(tc.original), &before)
			if !reflect.DeepEqual(before, after) {
				t.Errorf("mcp.json after uninstall = %s, want %s", data, tc.original)
			}
		})
	}
}

// piEngram answers as engram and pi do: setup and pi install add their package to settings.json, pi remove drops it.
func piEngram(t *testing.T, dir, version string, calls *[]string) engram.Deps {
	t.Helper()
	settings := filepath.Join(dir, "settings.json")
	edit := func(change func([]any) []any) {
		var doc map[string]any
		data, _ := os.ReadFile(settings)
		json.Unmarshal(data, &doc)
		packages, _ := doc["packages"].([]any)
		doc["packages"] = change(packages)
		data, _ = json.Marshal(doc)
		if err := os.WriteFile(settings, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return engram.Deps{
		Run: func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
			call := strings.Join(argv, " ")
			*calls = append(*calls, call)
			isEngram := func(v any) bool { return v == "npm:gentle-engram@0.9.0" || v == "npm:gentle-engram" }
			switch call {
			case "/b/engram version":
				return execrun.Result{Stdout: []byte("engram " + version + "\n")}, nil
			case "env PI_CODING_AGENT_DIR=" + dir + " /b/engram setup pi":
				edit(func(p []any) []any {
					if slices.ContainsFunc(p, isEngram) {
						return p
					}
					return append(p, "npm:gentle-engram@0.9.0")
				})
			case "env PI_CODING_AGENT_DIR=" + dir + " pi remove npm:gentle-engram":
				edit(func(p []any) []any { return slices.DeleteFunc(p, isEngram) })
			case "env PI_CODING_AGENT_DIR=" + dir + " pi install npm:pi-web-access":
				edit(func(p []any) []any { return append(slices.DeleteFunc(p, webAccess), "npm:pi-web-access") })
			case "env PI_CODING_AGENT_DIR=" + dir + " pi update --extension npm:pi-web-access":
			case "env PI_CODING_AGENT_DIR=" + dir + " pi remove npm:pi-web-access":
				edit(func(p []any) []any { return slices.DeleteFunc(p, webAccess) })
			default:
				t.Errorf("unexpected command %q", call)
			}
			return execrun.Result{}, nil
		},
		LookPath: func(string) (string, error) { return "/b/engram", nil },
	}
}

// webAccess reports whether a packages element names pi-web-access, in string or object form.
func webAccess(v any) bool {
	if m, ok := v.(map[string]any); ok {
		v = m["source"]
	}
	s, _ := v.(string)
	return s == "npm:pi-web-access" || strings.HasPrefix(s, "npm:pi-web-access@")
}

// piWeb is a Pi install opted out of Engram, so its only commands are the web access ones.
func piWeb(t *testing.T, settings string) (opts Options, out *bytes.Buffer, calls *[]string) {
	t.Helper()
	dir := t.TempDir()
	writeSettings(t, dir, settings)
	out, calls = &bytes.Buffer{}, &[]string{}
	return Options{
		Adapter:   pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
		BushiPath: "/opt/bin/bushi",
		Out:       out,
		RecordDir: filepath.Join(t.TempDir(), "record"),
		NoEngram:  true,
		Engram:    piEngram(t, dir, "3.8.0", calls),
	}, out, calls
}

func writeSettings(t *testing.T, dir, settings string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sameSettings(t *testing.T, dir, want string) {
	t.Helper()
	var got, wanted any
	data, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	json.Unmarshal(data, &got)
	json.Unmarshal([]byte(want), &wanted)
	if !reflect.DeepEqual(got, wanted) {
		t.Errorf("settings = %s, want %s", data, want)
	}
}

func TestAPiInstallAddsWebAccessThenUpdatesItAndUninstallTakesBackOnlyWhatItAdded(t *testing.T) {
	for _, tc := range []struct {
		name, original string
		added          bool
	}{
		{"no packages", `{}`, true},
		{"another package", `{"packages":["npm:mine"]}`, true},
		{"the user's, unpinned", `{"packages":["npm:pi-web-access"]}`, false},
		{"the user's, at another version", `{"packages":["npm:pi-web-access@0.40.0"]}`, false},
		{"the user's, with filters", `{"packages":[{"source":"npm:pi-web-access@0.40.0","skills":[]}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, out, calls := piWeb(t, tc.original)
			dir := opts.Adapter.ConfigDir()
			var want []string
			if tc.added {
				want = []string{"env PI_CODING_AGENT_DIR=" + dir + " pi install npm:pi-web-access", "env PI_CODING_AGENT_DIR=" + dir + " pi update --extension npm:pi-web-access"}
			}
			var states []string
			for range 2 {
				if err := Install(opts); err != nil {
					t.Fatal(err)
				}
				settings, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
				recorded, _ := os.ReadFile(manifest.Path(dir))
				states = append(states, string(settings)+string(recorded))
			}
			if states[0] != states[1] {
				t.Errorf("the second install changed the settings or the manifest:\n%s\n%s", states[0], states[1])
			}
			if !slices.Equal(*calls, want) || strings.Contains(out.String(), "warning") {
				t.Errorf("two installs ran %q, want %q; output:\n%s", *calls, want, out)
			}
			out.Reset()
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			if tc.added {
				want = append(want, "env PI_CODING_AGENT_DIR="+dir+" pi remove npm:pi-web-access")
			}
			if !slices.Equal(*calls, want) || strings.Contains(out.String(), "pi-web-access") != tc.added {
				t.Errorf("after uninstall the commands are %q, want %q; output:\n%s", *calls, want, out)
			}
			sameSettings(t, dir, tc.original)
		})
	}
}

func TestAPiInstallPutsItsRemovedWebAccessBack(t *testing.T) {
	opts, _, calls := piWeb(t, "{}")
	for range 2 {
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		sameSettings(t, opts.Adapter.ConfigDir(), `{"packages":["bushi/package","npm:pi-web-access"]}`)
		writeSettings(t, opts.Adapter.ConfigDir(), `{"packages":["bushi/package"]}`)
	}
	if len(*calls) != 2 || (*calls)[0] != (*calls)[1] {
		t.Errorf("commands = %q, want the package installed twice", *calls)
	}
}

func TestAWebAccessEntryTheUserReplacedBecomesTheirs(t *testing.T) {
	for _, theirs := range []string{`"npm:pi-web-access@0.48.0"`, `{"source":"npm:pi-web-access","skills":[]}`} {
		for _, reinstall := range []bool{false, true} {
			opts, _, calls := piWeb(t, "{}")
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			writeSettings(t, opts.Adapter.ConfigDir(), `{"packages":["bushi/package",`+theirs+`]}`)
			if reinstall {
				if err := Install(opts); err != nil {
					t.Fatal(err)
				}
			}
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			sameSettings(t, opts.Adapter.ConfigDir(), `{"packages":[`+theirs+`]}`)
			if len(*calls) != 1 {
				t.Errorf("commands = %q, want only the first install", *calls)
			}
		}
	}
}

func TestAFailedWebAccessInstallWarnsAndClaimsNothing(t *testing.T) {
	for name, runErr := range map[string]error{"pi fails": errors.New("npm not found"), "pi adds no entry": nil} {
		t.Run(name, func(t *testing.T) {
			opts, out, calls := piWeb(t, "{}")
			run := opts.Engram.Run
			opts.Engram.Run = func(context.Context, []string, time.Duration) (execrun.Result, error) {
				return execrun.Result{}, runErr
			}
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			if s := out.String(); !strings.Contains(s, "web search and fetch stay unavailable") || !strings.Contains(s, "run bushi install --runtime pi again\n") {
				t.Errorf("install output:\n%s", s)
			}
			writeSettings(t, opts.Adapter.ConfigDir(), `{"packages":["bushi/package","npm:pi-web-access"]}`)
			opts.Engram.Run = run
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			if len(*calls) != 0 {
				t.Errorf("uninstall removed a package Bushi did not add: %q", *calls)
			}
		})
	}
}

func TestAFailedWebAccessUpdateOrRemovalWarnsAndContinues(t *testing.T) {
	opts, out, _ := piWeb(t, "{}")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.Engram.Run = func(context.Context, []string, time.Duration) (execrun.Result, error) {
		return execrun.Result{}, errors.New("offline")
	}
	if err := Install(opts); err != nil || !strings.Contains(out.String(), "(offline); the installed version stays") {
		t.Errorf("install: %v, output:\n%s", err, out)
	}
	// The removal is only tried for a package still owned after the failed update.
	want := "(offline); run: env PI_CODING_AGENT_DIR=" + opts.Adapter.ConfigDir() + " pi remove npm:pi-web-access\n"
	if err := Uninstall(opts); err != nil || !strings.Contains(out.String(), want) {
		t.Errorf("uninstall: %v, output does not hold %q:\n%s", err, want, out)
	}
}

func TestADryRunOnPiNamesTheWebAccessCommandAndRunsNothing(t *testing.T) {
	opts, out, calls := piWeb(t, "{}")
	dry := opts
	dry.DryRun = true
	for i, command := range []string{"install", "update --extension"} {
		out.Reset()
		if err := Install(dry); err != nil {
			t.Fatal(err)
		}
		if want := "install would run: env PI_CODING_AGENT_DIR=" + opts.Adapter.ConfigDir() + " pi " + command + " npm:pi-web-access\n"; !strings.Contains(out.String(), want) || len(*calls) != i {
			t.Errorf("dry run ran %q, want output %q:\n%s", *calls, want, out)
		}
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAPiInstallLimitsWebAccessOnceAndLeavesTheUsersSettingsAlone(t *testing.T) {
	const theirs = `{"provider":"brave"}`
	for _, tc := range []struct {
		name, packages, before string
		// change is what the user does to the file after the first install.
		change      func(t *testing.T, path string)
		seeded      bool
		reinstalled string
	}{
		{name: "untouched", seeded: true, reinstalled: "seed"},
		{name: "deleted", seeded: true, change: func(t *testing.T, path string) { os.Remove(path) }},
		{name: "changed", seeded: true, change: func(t *testing.T, path string) { os.WriteFile(path, []byte(theirs), 0o644) }, reinstalled: theirs},
		{name: "already there", before: theirs, reinstalled: theirs},
		{name: "the user's own package", packages: `"npm:pi-web-access"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, _, _ := piWeb(t, `{"packages":[`+tc.packages+`]}`)
			path := filepath.Join(opts.Adapter.ConfigDir(), "web-search.json")
			if tc.before != "" {
				os.WriteFile(path, []byte(tc.before), 0o644)
			}
			read := func() string {
				data, _ := os.ReadFile(path)
				return string(data)
			}
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			seed := read()
			if got := strings.Contains(seed, `"retrievalOnly": true`) && strings.Contains(seed, `"allowedProviders": ["exa", "parallel-mcp"]`); got != tc.seeded {
				t.Fatalf("after install web-search.json = %q, want seeded %v", seed, tc.seeded)
			}
			if tc.change != nil {
				tc.change(t, path)
			}
			want, left := tc.reinstalled, tc.reinstalled
			if want == "seed" {
				want, left = seed, ""
			}
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			if got := read(); got != want {
				t.Errorf("after a second install web-search.json = %q, want %q", got, want)
			}
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			if got := read(); got != left {
				t.Errorf("after uninstall web-search.json = %q, want %q", got, left)
			}
		})
	}
}

func TestUninstallWithoutAPiInstallDoesNotClaimTheUsersWebSettings(t *testing.T) {
	opts, out, _ := piWeb(t, "{}")
	if err := os.WriteFile(filepath.Join(opts.Adapter.ConfigDir(), "web-search.json"), []byte(`{"provider":"brave"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil || !strings.Contains(out.String(), "no Bushi install found") {
		t.Errorf("uninstall: %v, output:\n%s", err, out)
	}
}

func TestClaudeCodeRunsNoCompanionCommand(t *testing.T) {
	opts := withRecord(t, setup(t))
	opts.NoEngram = true
	opts.Engram = piEngram(t, t.TempDir(), "3.8.0", &[]string{})
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(manifest.Path(opts.Adapter.ConfigDir())); strings.Contains(string(data), "companions") {
		t.Errorf("manifest = %s", data)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
}

func TestAPiInstallSetsEngramUpAndUninstallTakesBackOnlyWhatItAdded(t *testing.T) {
	for _, tc := range []struct{ name, original string }{
		{"no Engram before", `{"packages":["npm:mine"]}`},
		{"the user's own Engram package", `{"packages":["npm:mine","npm:gentle-engram"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			settings := filepath.Join(dir, "settings.json")
			if err := os.WriteFile(settings, []byte(tc.original), 0o644); err != nil {
				t.Fatal(err)
			}
			var calls []string
			out := &bytes.Buffer{}
			opts := Options{
				Adapter:   pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
				BushiPath: "/opt/bin/bushi",
				Out:       out,
				RecordDir: filepath.Join(t.TempDir(), "record"),
				Engram:    piEngram(t, dir, "3.8.0", &calls),
			}
			setups := func() int {
				return len(slices.DeleteFunc(slices.Clone(calls), func(c string) bool { return !strings.HasSuffix(c, "setup pi") }))
			}
			for range 2 {
				if err := Install(opts); err != nil {
					t.Fatal(err)
				}
			}
			if n := setups(); n != 1 {
				t.Errorf("two installs ran engram setup pi %d times, want 1: %q", n, calls)
			}
			if data, _ := os.ReadFile(settings); !strings.Contains(string(data), "npm:gentle-engram") {
				t.Errorf("no Engram package after install: %s", data)
			}
			if strings.Contains(out.String(), "warning") {
				t.Errorf("install warned:\n%s", out)
			}
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			var before, after any
			data, _ := os.ReadFile(settings)
			json.Unmarshal(data, &after)
			json.Unmarshal([]byte(tc.original), &before)
			if !reflect.DeepEqual(before, after) {
				t.Errorf("settings after uninstall = %s, want %s", data, tc.original)
			}
		})
	}
}

func TestAPiInstallWarnsBelowPisEngramFloor(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	var calls []string
	out := &bytes.Buffer{}
	if err := Install(Options{
		Adapter:   pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
		BushiPath: "/opt/bin/bushi",
		Out:       out,
		RecordDir: filepath.Join(t.TempDir(), "record"),
		Engram:    piEngram(t, dir, "3.7.2", &calls),
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "engram 3.7.2 at /b/engram is older than 3.8.0") {
		t.Errorf("install did not warn about the floor:\n%s", out)
	}
}

func TestAFailedEngramSetupOnPiNamesThePiInstallCommand(t *testing.T) {
	dir := t.TempDir()
	out := &bytes.Buffer{}
	if err := Install(Options{
		Adapter:   pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
		BushiPath: "/opt/bin/bushi",
		Out:       out,
		RecordDir: filepath.Join(t.TempDir(), "record"),
		Engram: engram.Deps{
			Run: func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
				if argv[len(argv)-1] == "version" {
					return execrun.Result{Stdout: []byte("engram 3.8.0\n")}, nil
				}
				return execrun.Result{}, errors.New("offline")
			},
			LookPath: func(string) (string, error) { return "/b/engram", nil },
		},
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "until it succeeds: run bushi install --runtime pi again\n") {
		t.Errorf("install output:\n%s", out)
	}
}

func TestTheLastClaudeCodeUninstallRestoresItsModeWhilePiStaysInstalled(t *testing.T) {
	fake := &fakeEngram{present: true, mode: "full"}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	piDir := t.TempDir()
	if err := Install(Options{
		Adapter:   pi.Adapter{Dir: piDir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
		BushiPath: "/opt/bin/bushi",
		Out:       &bytes.Buffer{},
		RecordDir: opts.RecordDir,
	}); err != nil {
		t.Fatal(err)
	}
	withModeFile(t, &opts, "slim")
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if mode, err := engram.ReadMode(opts.Engram.ModeFile, "claude-code"); err != nil || mode != "full" {
		t.Errorf("mode after the last Claude Code uninstall = %q, %v, want full", mode, err)
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Engram.PreviousProtocolMode) != 0 || len(r.Installs) != 1 {
		t.Errorf("record = %+v, want only the Pi install and no saved mode", r)
	}
}

func TestAPiInstallSeedsThePermissionRulesOnce(t *testing.T) {
	const theirs = `{"permissions":{"deny":["WebSearch"]}}`
	for _, tc := range []struct {
		name, before string
		change       func(path string)
		reinstalled  string
	}{
		{name: "untouched", reinstalled: "seed"},
		{name: "deleted", change: func(path string) { os.Remove(path) }},
		{name: "changed", change: func(path string) { os.WriteFile(path, []byte(theirs), 0o644) }, reinstalled: theirs},
		{name: "already there", before: theirs, reinstalled: theirs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, out, _ := piWeb(t, "{}")
			path := filepath.Join(opts.Adapter.ConfigDir(), "bushi", "permissions.json")
			if tc.before != "" {
				os.MkdirAll(filepath.Dir(path), 0o755)
				os.WriteFile(path, []byte(tc.before), 0o644)
			}
			read := func() string {
				data, _ := os.ReadFile(path)
				return string(data)
			}
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			seed := read()
			if tc.before == "" {
				var got struct{ Permissions struct{ Deny []string } }
				if err := json.Unmarshal([]byte(seed), &got); err != nil || !slices.Equal(got.Permissions.Deny, content.BaseDeny().Rules()) {
					t.Fatalf("seeded %q, %v", seed, err)
				}
			} else if seed != tc.before {
				t.Fatalf("install changed the user's file to %q", seed)
			}
			if tc.change != nil {
				tc.change(path)
			}
			want := tc.reinstalled
			if want == "seed" {
				want = seed
			}
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			if got := read(); got != want {
				t.Errorf("after a second install %q, want %q", got, want)
			}
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			// Uninstall deletes Bushi's directory whole, and says so.
			if got := read(); got != "" || strings.Contains(out.String(), planLine("keep", "permissions", path)) {
				t.Errorf("after uninstall %q, output:\n%s", got, out)
			}
		})
	}
}
