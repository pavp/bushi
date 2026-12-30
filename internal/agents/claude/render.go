package claude

import (
	"context"
	"encoding/json"
	"github.com/pavp/bushi/internal/config"
	"path/filepath"
	"strconv"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

const (
	styleName = "Bushi"
	RuntimeID = "claude-code"
	// RenderVersion changes whenever Render's output changes for the same desired state, so installs see the skew.
	RenderVersion = 16
)

// Adapter describes Bushi's desired state in Claude Code's formats and locations; core writes it.
type Adapter struct {
	Root Root
	// Version reads the installed Claude Code version; nil skips the minimum-version check.
	Version func(context.Context) (string, error)
	// Getenv reads the raw environment for doctor's checks; nil skips them.
	Getenv func(string) string
	Home   string
	GOOS   string
	// Cwd is the project directory doctor evaluates project settings and agents for; empty skips those checks.
	Cwd string
	// ManagedDir holds managed-settings.json and managed-settings.d/ (empty when the OS has none).
	ManagedDir string
	// Probe checks that the docs server answers; nil skips the network check (--offline).
	Probe func(ctx context.Context, url string) error
}

func (a Adapter) RuntimeID() string  { return RuntimeID }
func (a Adapter) ConfigDir() string  { return a.Root.Dir }
func (a Adapter) RenderVersion() int { return RenderVersion }

func (a Adapter) InstallCommand() string { return claudeHost.Install }

// Preflight refuses nothing: Claude Code's runtime checks only warn.
func (a Adapter) Preflight() error { return nil }

// Features is the zero value: Claude Code's vocabulary and every section.
func (a Adapter) Features() content.Features { return content.Features{} }

// EngramSetup is the command that installs Engram's Claude Code plugin; it targets the config
// directory through the inherited CLAUDE_CONFIG_DIR, the same variable Bushi resolved.
func (a Adapter) EngramSetup(engramPath string) []string {
	return []string{engramPath, "setup", RuntimeID, "--protocol=slim", "--allow-memory-writes"}
}
func (a Adapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	return Render(a.Root, state, bushiPath)
}

// Render is pure: owned files come first, so settings.json never points at a file not yet on disk.
func Render(root Root, state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	settings := filepath.Join(root.Dir, "settings.json")
	command := bushiPath + " hook session-start"
	hookEntry, err := json.Marshal(map[string]any{
		"hooks": []map[string]any{{"type": "command", "command": command, "timeout": 10}},
	})
	if err != nil {
		return nil, err
	}
	postCommand := bushiPath + " hook post-tool-use"
	postEntry, err := json.Marshal(map[string]any{
		"matcher": "Edit|Write|NotebookEdit",
		"hooks":   []map[string]any{{"type": "command", "command": postCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	bashCommand := bushiPath + " hook post-tool-use-bash"
	bashEntry, err := json.Marshal(map[string]any{
		"matcher": "Bash",
		"hooks":   []map[string]any{{"type": "command", "command": bashCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	worktreeCommand := bushiPath + " hook post-tool-use-worktree"
	worktreeEntry, err := json.Marshal(map[string]any{
		"matcher": "EnterWorktree",
		"hooks":   []map[string]any{{"type": "command", "command": worktreeCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	commitCommand := bushiPath + " hook pre-tool-use-bash"
	commitEntry, err := json.Marshal(map[string]any{
		"matcher": "Bash",
		// No if condition: the state check needs bare writes such as rm or a redirect.
		"hooks": []map[string]any{{"type": "command", "command": commitCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	agentCommand := bushiPath + " hook pre-tool-use-agent"
	agentEntry, err := json.Marshal(map[string]any{
		"matcher": "Agent|SendMessage",
		"hooks":   []map[string]any{{"type": "command", "command": agentCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	editCommand := bushiPath + " hook pre-tool-use-edit"
	editEntry, err := json.Marshal(map[string]any{
		"matcher": "Edit|Write|NotebookEdit",
		"hooks":   []map[string]any{{"type": "command", "command": editCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	verifierStartCommand := bushiPath + " hook subagent-start"
	verifierStartEntry, err := json.Marshal(map[string]any{
		"matcher": "bushi-verifier",
		"hooks":   []map[string]any{{"type": "command", "command": verifierStartCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	verifierStopCommand := bushiPath + " hook subagent-stop"
	verifierStopEntry, err := json.Marshal(map[string]any{
		"matcher": "bushi-verifier",
		"hooks":   []map[string]any{{"type": "command", "command": verifierStopCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	batchCommand := bushiPath + " hook post-tool-batch"
	batchEntry, err := json.Marshal(map[string]any{
		"hooks": []map[string]any{{"type": "command", "command": batchCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	promptCommand := bushiPath + " hook user-prompt-submit"
	promptEntry, err := json.Marshal(map[string]any{
		"hooks": []map[string]any{{"type": "command", "command": promptCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	compactCommand := bushiPath + " hook pre-compact"
	compactEntry, err := json.Marshal(map[string]any{
		"hooks": []map[string]any{{"type": "command", "command": compactCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	stopCommand := bushiPath + " hook stop"
	stopEntry, err := json.Marshal(map[string]any{
		"hooks": []map[string]any{{"type": "command", "command": stopCommand, "timeout": 5}},
	})
	if err != nil {
		return nil, err
	}
	styleValue, _ := json.Marshal(styleName)
	outputStyle := "---\nname: " + styleName + "\ndescription: " + content.StyleDescription + "\n---\n\n" + state.OutputStyle

	out := []plan.Desired{file("output-style", filepath.Join(root.Dir, "output-styles", "bushi.md"), outputStyle)}
	for _, a := range state.Agents {
		out = append(out, file("agent."+a.Name, filepath.Join(root.Dir, "agents", a.Name+".md"), agentFile(a)))
	}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			out = append(out, file("skill."+s.Name+"/"+f.Path, filepath.Join(root.Dir, "skills", s.Name, filepath.FromSlash(f.Path)), f.Content))
		}
	}
	style, err := jsonEntry("settings.outputStyle", manifest.KindJSON, settings, []string{"outputStyle"}, "", styleValue)
	if err != nil {
		return nil, err
	}
	style.OnForeign = plan.OverwritePrevious
	// The object form, not false: settings.json holds this form on real installs, and Claude Code before
	// 2.1.281 skips a whole settings file whose attribution is false.
	attribution, err := jsonEntry("settings.attribution", manifest.KindJSON, settings, []string{"attribution"}, "", []byte(`{"commit":"","pr":"","sessionUrl":false}`))
	if err != nil {
		return nil, err
	}
	hook, err := jsonEntry("settings.hooks.SessionStart", manifest.KindJSONElement, settings, []string{"hooks", "SessionStart"}, command, hookEntry)
	if err != nil {
		return nil, err
	}
	post, err := jsonEntry("settings.hooks.PostToolUse", manifest.KindJSONElement, settings, []string{"hooks", "PostToolUse"}, postCommand, postEntry)
	if err != nil {
		return nil, err
	}
	bash, err := jsonEntry("settings.hooks.PostToolUse.Bash", manifest.KindJSONElement, settings, []string{"hooks", "PostToolUse"}, bashCommand, bashEntry)
	if err != nil {
		return nil, err
	}
	entered, err := jsonEntry("settings.hooks.PostToolUse.EnterWorktree", manifest.KindJSONElement, settings, []string{"hooks", "PostToolUse"}, worktreeCommand, worktreeEntry)
	if err != nil {
		return nil, err
	}
	commit, err := jsonEntry("settings.hooks.PreToolUse.Bash", manifest.KindJSONElement, settings, []string{"hooks", "PreToolUse"}, commitCommand, commitEntry)
	if err != nil {
		return nil, err
	}
	launch, err := jsonEntry("settings.hooks.PreToolUse.Agent", manifest.KindJSONElement, settings, []string{"hooks", "PreToolUse"}, agentCommand, agentEntry)
	if err != nil {
		return nil, err
	}
	gate, err := jsonEntry("settings.hooks.PreToolUse.Edit", manifest.KindJSONElement, settings, []string{"hooks", "PreToolUse"}, editCommand, editEntry)
	if err != nil {
		return nil, err
	}
	verifierStart, err := jsonEntry("settings.hooks.SubagentStart", manifest.KindJSONElement, settings, []string{"hooks", "SubagentStart"}, verifierStartCommand, verifierStartEntry)
	if err != nil {
		return nil, err
	}
	verifierStop, err := jsonEntry("settings.hooks.SubagentStop", manifest.KindJSONElement, settings, []string{"hooks", "SubagentStop"}, verifierStopCommand, verifierStopEntry)
	if err != nil {
		return nil, err
	}
	batch, err := jsonEntry("settings.hooks.PostToolBatch", manifest.KindJSONElement, settings, []string{"hooks", "PostToolBatch"}, batchCommand, batchEntry)
	if err != nil {
		return nil, err
	}
	stop, err := jsonEntry("settings.hooks.Stop", manifest.KindJSONElement, settings, []string{"hooks", "Stop"}, stopCommand, stopEntry)
	if err != nil {
		return nil, err
	}
	prompt, err := jsonEntry("settings.hooks.UserPromptSubmit", manifest.KindJSONElement, settings, []string{"hooks", "UserPromptSubmit"}, promptCommand, promptEntry)
	if err != nil {
		return nil, err
	}
	compact, err := jsonEntry("settings.hooks.PreCompact", manifest.KindJSONElement, settings, []string{"hooks", "PreCompact"}, compactCommand, compactEntry)
	if err != nil {
		return nil, err
	}
	for _, h := range []*plan.Desired{&hook, &post, &bash, &entered, &commit, &launch, &gate, &verifierStart, &verifierStop, &batch, &stop, &prompt, &compact} {
		h.OnForeign = plan.OverwriteIf
		h.Overwritable = onlyBushiHooks
	}
	out = append(out, style, attribution, hook, post, bash, entered, commit, launch, gate, verifierStart, verifierStop, batch, stop, prompt, compact)
	var deny []string
	for _, c := range state.Deny.Commands {
		deny = append(deny, "Bash("+c+")")
	}
	for _, p := range state.Deny.Paths {
		deny = append(deny, "Read("+p+")", "Edit("+p+")")
	}
	for _, rule := range deny {
		value, err := json.Marshal(rule)
		if err != nil {
			return nil, err
		}
		seed, err := jsonEntry("settings.permissions.deny."+rule, manifest.KindJSONElement, settings, []string{"permissions", "deny"}, rule, value)
		if err != nil {
			return nil, err
		}
		seed.SeedIf = noDenyList
		out = append(out, seed)
	}
	if docs := state.DocsLookup; docs != nil {
		server, err := json.Marshal(map[string]string{"type": "http", "url": docs.URL})
		if err != nil {
			return nil, err
		}
		entry, err := jsonEntry("claude.mcpServers."+docs.Name, manifest.KindJSON, root.ClaudeJSON, []string{"mcpServers", docs.Name}, "", server)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, nil
}

// onlyBushiHooks lets install take over a hand-written entry that runs nothing but Bushi hook
// commands; an entry that also runs a command of the user's stays theirs.
func onlyBushiHooks(foreign []byte) bool {
	var entry struct {
		Hooks []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	}
	if json.Unmarshal(foreign, &entry) != nil || len(entry.Hooks) == 0 {
		return false
	}
	for _, h := range entry.Hooks {
		if !content.IsBushiHookCommand(h.Command) {
			return false
		}
	}
	return true
}

// PermissionModes are the values Claude Code takes for permissions.defaultMode.
var PermissionModes = config.PermissionModes

// PermissionMode sets permissions.defaultMode, keeping the value it replaces for uninstall.
func (a Adapter) PermissionMode(mode string) (plan.Desired, error) {
	value, err := json.Marshal(mode)
	if err != nil {
		return plan.Desired{}, err
	}
	d, err := jsonEntry("settings.permissions.defaultMode", manifest.KindJSON, filepath.Join(a.Root.Dir, "settings.json"), []string{"permissions", "defaultMode"}, "", value)
	d.OnForeign = plan.OverwritePrevious
	d.Reclaim = true
	return d, err
}

func noDenyList(doc []byte) bool {
	_, ok, err := jsonedit.Get(doc, []string{"permissions", "deny"})
	return err == nil && !ok
}

func agentFile(a content.Agent) string {
	tools := "tools: Read, Glob, Grep, Bash"
	if a.Access == content.AccessWrite {
		tools = "disallowedTools: Agent"
	}
	if a.Access == content.AccessCoordinate {
		// TaskStop ends a lens that hangs, which would hold the whole review.
		tools += ", Agent, TaskStop"
	}
	if a.Access == content.AccessReview || a.Access == content.AccessCoordinate {
		tools += "\nomitClaudeMd: true"
	}
	if a.Model != "" {
		tools += "\nmodel: " + a.Model
	}
	if a.Effort != "" {
		tools += "\neffort: " + a.Effort
	}
	if a.MaxTurns > 0 {
		tools += "\nmaxTurns: " + strconv.Itoa(a.MaxTurns)
	}
	return "---\nname: " + a.Name + "\ndescription: " + a.Description + "\n" + tools + "\n---\n\n" + a.Body
}

func file(id, path, content string) plan.Desired {
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindFile, File: path, Hash: manifest.HashBytes([]byte(content))},
		Content: []byte(content),
	}
}

func jsonEntry(id string, kind manifest.Kind, path string, jsonPath []string, match string, value []byte) (plan.Desired, error) {
	hash, err := manifest.HashJSON(value)
	if err != nil {
		return plan.Desired{}, err
	}
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: kind, File: path, JSONPath: jsonPath, Match: match, Hash: hash},
		Content: value,
	}, nil
}
