package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
)

type fakeEngram struct {
	present, brew bool
	calls         []string
	onSetup       func()
	mode          string
	version       string
	configDir     string
}

func (f *fakeEngram) deps() engram.Deps {
	return engram.Deps{
		Run: func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
			f.calls = append(f.calls, strings.Join(argv, " "))
			if argv[0] == "/b/brew" {
				f.present = true
			}
			if strings.Join(argv, " ") == "claude plugin uninstall engram@engram --keep-data" && f.configDir != "" {
				// Claude Code leaves the registry with an empty plugins map, not a missing file.
				os.WriteFile(filepath.Join(f.configDir, "plugins", "installed_plugins.json"), []byte(`{"version":2,"plugins":{}}`), 0o644)
				dropKey(filepath.Join(f.configDir, "settings.json"), "enabledPlugins", "engram@engram")
			}
			if strings.Join(argv, " ") == "claude mcp remove engram --scope user" && f.configDir != "" {
				dropKey(filepath.Join(f.configDir, ".claude.json"), "mcpServers", "engram")
			}
			if len(argv) > 1 && argv[1] == "setup" {
				f.mode = "slim"
				if f.onSetup != nil {
					f.onSetup()
				}
			}
			if len(argv) > 1 && argv[1] == "protocol-mode" {
				if f.mode == "" {
					return execrun.Result{}, errors.New("protocol-mode: exit 1")
				}
				return execrun.Result{Stdout: []byte(f.mode + "\n")}, nil
			}
			v := f.version
			if v == "" {
				v = "3.7.2"
			}
			return execrun.Result{Stdout: []byte("engram " + v + "\n")}, nil
		},
		LookPath: func(name string) (string, error) {
			if name == "engram" && f.present {
				return "/b/engram", nil
			}
			if name == "brew" && f.brew {
				return "/b/brew", nil
			}
			return "", errors.New("not found")
		},
	}
}

func TestInstallInstallsAMissingEngramAndRecordsOwnership(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{brew: true}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	r := loadRecord(t, opts.RecordDir)
	if r.Engram.Binary == nil || *r.Engram.Binary != (globalrecord.EngramBinary{Method: globalrecord.MethodBrew, Formula: engram.Formula}) {
		t.Errorf("record engram = %+v", r.Engram.Binary)
	}
}

func TestInstallReusesAnEngramOnPathWithoutOwningIt(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{present: true, brew: true}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if r := loadRecord(t, opts.RecordDir); r.Engram.Binary != nil {
		t.Errorf("reused engram recorded as owned: %+v", r.Engram.Binary)
	}
	for _, c := range fake.calls {
		if strings.Contains(c, "brew") {
			t.Errorf("ran %q for an engram already on PATH", c)
		}
	}
}

func TestAnEngramFailureWarnsAndNeverFailsTheInstall(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	opts.Engram.HTTP = nil
	opts.Engram.GOOS = "plan9"
	var out bytes.Buffer
	opts.Out = &out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "warning: could not install engram: no engram download for plan9") {
		t.Errorf("output lacks the warning:\n%s", out.String())
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Installs) != 1 || r.Engram.Binary != nil {
		t.Errorf("record = %+v", r)
	}
}

func TestInstallSkipsEngramWhenOptedOutAndPlansItOnADryRun(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{brew: true}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	var out bytes.Buffer
	opts.Out, opts.DryRun = &out, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "engram is not on PATH; install would add it with brew install "+engram.Formula) || fake.present {
		t.Errorf("dry run: present=%v, output:\n%s", fake.present, out.String())
	}
	opts.DryRun, opts.NoEngram = false, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if fake.present || len(fake.calls) != 0 {
		t.Errorf("opted-out install ran %v", fake.calls)
	}
}

// dropKey removes one key the way Claude Code's CLI does, leaving its container even when empty.
func dropKey(file, container, key string) {
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	doc := map[string]any{}
	if json.Unmarshal(data, &doc) != nil {
		return
	}
	if m, ok := doc[container].(map[string]any); ok {
		delete(m, key)
	}
	out, _ := json.MarshalIndent(doc, "", "  ")
	os.WriteFile(file, out, 0o644)
}
