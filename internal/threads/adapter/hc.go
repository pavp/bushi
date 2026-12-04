// Package adapter starts and watches threads in a terminal multiplexer. The hc adapter drives Herdr's hc CLI.
package adapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Spec is what a thread is launched with; Argv carries no prompt, the brief is sent once the session is up.
type Spec struct {
	Name   string
	Dir    string
	Env    map[string]string
	Argv   []string
	Brief  string
	Labels map[string]string
}

// Started is a launched thread. Blocked names what holds it before the brief went in ("trust": a dialog only
// the user may answer); Notes are best-effort steps that failed without stopping the launch.
type Started struct {
	Handle  string
	Blocked string
	Notes   []string
}

// Adapter launches threads; the state file is the record, the adapter only starts and reports.
type Adapter interface {
	Name() string
	Detect() bool
	WorktreeDir(repo, branch string) (string, error)
	Launch(s Spec) (Started, error)
}

// startupWait is how long a launch waits for Claude Code's first idle, in seconds.
const startupWait = "180"

// HC is the adapter for Herdr's hc; Run returns a command's stdout and exit code.
type HC struct {
	Run      func(name string, args ...string) ([]byte, int, error)
	Getenv   func(string) string
	LookPath func(string) (string, error)
	Home     string
}

// NewHC returns the hc adapter for this process.
func NewHC() HC {
	home, _ := os.UserHomeDir()
	return HC{Run: run, Getenv: os.Getenv, LookPath: exec.LookPath, Home: home}
}

func run(name string, args ...string) ([]byte, int, error) {
	out, err := exec.Command(name, args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out, exit.ExitCode(), nil
	}
	return out, 0, err
}

func (HC) Name() string { return "herdr-hc" }

// Detect reports whether this session runs in a Herdr terminal with hc available.
func (h HC) Detect() bool {
	if h.Getenv("HC_TERMINAL_ID") == "" {
		return false
	}
	_, err := h.LookPath("hc")
	return err == nil
}

// WorktreeDir is where Herdr keeps worktrees: worktrees.directory in its settings, else ~/.herdr/worktrees,
// then the repository's name and the branch with slashes as dashes.
func (h HC) WorktreeDir(repo, branch string) (string, error) {
	dir := filepath.Join(h.Home, ".herdr", "worktrees")
	if data, err := os.ReadFile(filepath.Join(h.Home, ".config", "herdr-app", "settings.json")); err == nil {
		var cfg struct {
			Worktrees struct {
				Directory string `json:"directory"`
			} `json:"worktrees"`
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			return "", fmt.Errorf("herdr settings: %w", err)
		}
		if cfg.Worktrees.Directory != "" {
			dir = cfg.Worktrees.Directory
		}
	}
	return filepath.Join(dir, filepath.Base(repo), strings.ReplaceAll(branch, "/", "-")), nil
}

type terminal struct {
	Address string            `json:"address"`
	Labels  map[string]string `json:"labels"`
}

type waitResult struct {
	Ended  bool   `json:"ended"`
	Reason string `json:"reason"`
	Status string `json:"status"`
}

// hc runs hc and decodes its JSON stdout into v; a non-zero exit is an error carrying what hc printed.
func (h HC) hc(v any, args ...string) (int, error) {
	out, code, err := h.Run("hc", args...)
	if err != nil {
		return code, err
	}
	if code != 0 {
		return code, fmt.Errorf("hc %s: exit %d: %s", args[0], code, strings.TrimSpace(string(out)))
	}
	if v == nil {
		return 0, nil
	}
	if err := json.Unmarshal(out, v); err != nil {
		return 0, fmt.Errorf("hc %s: %w", args[0], err)
	}
	return 0, nil
}

// Launch opens the thread in its own tab of the coordinator's space with no prompt, waits for Claude Code to
// settle, then sends the brief once and names the tab. A dialog at start-up is reported, never answered.
func (h HC) Launch(s Spec) (Started, error) {
	var self terminal
	if _, err := h.hc(&self, "get", h.Getenv("HC_TERMINAL_ID"), "--json"); err != nil {
		return Started{}, err
	}
	args := []string{"run", "--bg", "--json", "--name", s.Name, "--cwd", s.Dir, "--outlive-parent"}
	if space := self.Labels["herdr.space"]; space != "" {
		args = append(args, "--label", "herdr.space="+space)
	}
	for _, k := range slices.Sorted(maps.Keys(s.Labels)) {
		args = append(args, "--label", k+"="+s.Labels[k])
	}
	args = append(args, "--", "env")
	for _, k := range slices.Sorted(maps.Keys(s.Env)) {
		args = append(args, k+"="+s.Env[k])
	}
	var t terminal
	if _, err := h.hc(&t, append(args, s.Argv...)...); err != nil {
		return Started{}, err
	}
	st := Started{Handle: t.Address}
	var w waitResult
	if _, err := h.hc(&w, "wait", t.Address, "--json", "--timeout", startupWait); err != nil {
		return st, err
	}
	switch {
	case w.Reason == "status" && w.Status == "blocked":
		st.Blocked = "trust"
		return st, nil
	case !w.Ended || w.Reason != "status":
		return st, fmt.Errorf("thread %s did not settle after start-up: %s %s", t.Address, w.Reason, w.Status)
	}
	if code, err := h.hc(nil, "send", t.Address, s.Brief, "--json"); code == 9 {
		st.Blocked = "trust"
		return st, nil
	} else if err != nil {
		return st, err
	}
	st.Notes = h.nameTab(t.Address, s.Name)
	return st, nil
}

// nameTab names the thread's tab after it; Herdr names a new tab by its number otherwise.
func (h HC) nameTab(handle, name string) []string {
	var t terminal
	if _, err := h.hc(&t, "get", handle, "--json"); err != nil || t.Labels["herdr.tab"] == "" {
		return []string{"tab of " + handle + " not found, left unnamed"}
	}
	if out, code, err := h.Run("herdr-app", "do", "tab.rename", "--id", t.Labels["herdr.tab"], "--name", name); err != nil || code != 0 {
		return []string{fmt.Sprintf("tab %s not renamed: %s", t.Labels["herdr.tab"], strings.TrimSpace(string(out)))}
	}
	return nil
}
