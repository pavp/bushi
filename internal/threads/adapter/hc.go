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
	"strconv"
	"strings"
	"time"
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

// Event is news about one thread (Handle) or about the waiter: stopped, blocked, error, gone, or, with no
// Handle, message (someone wrote to the coordinator) and timeout.
type Event struct {
	Handle string
	Kind   string
}

// ErrBlocked is a send refused because the thread shows a prompt only the user may answer.
var ErrBlocked = errors.New("the thread waits on a prompt for the user")

// Adapter launches and watches threads; the state file is the record, the adapter only starts and reports.
type Adapter interface {
	Name() string
	Detect() bool
	WorktreeDir(repo, branch string) (string, error)
	Launch(s Spec) (Started, error)
	Wake(handles []string, timeout time.Duration) ([]Event, error)
	Send(handle, text string) error
	Focus(handle string) error
	Clean(handle string) error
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
	Status  struct {
		State string `json:"state"`
	} `json:"status"`
}

type waitResult struct {
	Terminal string       `json:"terminal"`
	Ended    bool         `json:"ended"`
	Reason   string       `json:"reason"`
	Status   string       `json:"status"`
	Children []waitResult `json:"children"`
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
	w, err := h.settle(t.Address)
	if err != nil {
		return st, err
	}
	switch {
	case w.Reason == "status" && w.Status == "blocked":
		st.Blocked = "trust"
		return st, nil
	case !w.Ended || w.Reason != "status":
		return st, fmt.Errorf("thread %s did not settle after start-up: %s %s", t.Address, w.Reason, w.Status)
	}
	if err := h.Send(t.Address, s.Brief); errors.Is(err, ErrBlocked) {
		st.Blocked = "trust"
		return st, nil
	} else if err != nil {
		return st, err
	}
	st.Notes = h.nameTab(t.Address, s.Name)
	return st, nil
}

// settle waits for the thread's first idle or prompt. A message to the coordinator also ends hc wait, and
// Herdr sends one when the thread blocks, so on a message the thread's own status decides, and a thread still
// working is waited on again.
func (h HC) settle(handle string) (waitResult, error) {
	var w waitResult
	for range 5 {
		if _, err := h.hc(&w, "wait", handle, "--json", "--timeout", startupWait); err != nil || w.Reason != "message" {
			return w, err
		}
		var t terminal
		if _, err := h.hc(&t, "get", handle, "--json"); err != nil {
			return w, err
		}
		if t.Status.State == "blocked" || t.Status.State == "idle" {
			return waitResult{Terminal: handle, Ended: true, Reason: "status", Status: t.Status.State}, nil
		}
	}
	return w, nil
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

// Wake waits for the next news of the coordinator's children and reports it for the given handles only;
// a child still working says nothing.
func (h HC) Wake(handles []string, timeout time.Duration) ([]Event, error) {
	var w waitResult
	if _, err := h.hc(&w, "wait", "--children", "any", "--json", "--timeout", strconv.Itoa(int(timeout.Seconds()))); err != nil {
		return nil, err
	}
	if w.Reason == "message" || w.Reason == "timeout" {
		return []Event{{Kind: w.Reason}}, nil
	}
	var out []Event
	for _, c := range w.Children {
		if !slices.Contains(handles, c.Terminal) {
			continue
		}
		switch {
		case c.Reason == "exit":
			out = append(out, Event{c.Terminal, "gone"})
		case c.Reason != "status":
		case c.Status == "blocked" || c.Status == "error":
			out = append(out, Event{c.Terminal, c.Status})
		default:
			out = append(out, Event{c.Terminal, "stopped"})
		}
	}
	return out, nil
}

// Send types text into the thread and submits it, once; a thread showing a prompt refuses it with
// ErrBlocked, and nothing forces it through.
func (h HC) Send(handle, text string) error {
	code, err := h.hc(nil, "send", handle, text, "--json")
	if code == 9 {
		return ErrBlocked
	}
	return err
}

// Herdr learns of a terminal hc just started a moment later; until then agent.focus says it has no running
// terminal by that name. Observed: refused at once, shown 300 ms later.
const focusTries = 10

var focusPause = 200 * time.Millisecond

// Focus shows the thread's agent to the user.
func (h HC) Focus(handle string) error {
	for try := 1; ; try++ {
		out, code, err := h.Run("herdr-app", "do", "agent.focus", "--terminal", handle)
		if err != nil {
			return err
		} else if code == 0 {
			return nil
		}
		if try == focusTries || !strings.Contains(string(out), "no running terminal") {
			return fmt.Errorf("herdr-app agent.focus %s: exit %d: %s", handle, code, strings.TrimSpace(string(out)))
		}
		time.Sleep(focusPause)
	}
}

// Clean ends and removes a thread's terminal, only one carrying the bushi.task label Launch gives; a terminal
// already gone is clean.
func (h HC) Clean(handle string) error {
	var t terminal
	if code, err := h.hc(&t, "get", handle, "--json"); code == 3 {
		return nil
	} else if err != nil {
		return err
	}
	if t.Labels["bushi.task"] == "" {
		return fmt.Errorf("terminal %s was not started by bushi thread start; left as it is", handle)
	}
	if code, err := h.hc(nil, "kill", handle, "--json"); err != nil && code != 11 {
		return err
	}
	_, err := h.hc(nil, "rm", handle, "--json")
	return err
}
