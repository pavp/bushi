package pi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/permission"
	"github.com/pavp/bushi/internal/plan"
)

// permissionsPath holds the user's rules for Pi, in the shape and syntax of Claude Code's settings.
func permissionsPath(dir string) string { return filepath.Join(dir, "bushi", "permissions.json") }

type permissionRules struct {
	Allow []string `json:"allow,omitempty"`
	Ask   []string `json:"ask,omitempty"`
	Deny  []string `json:"deny"`
}

type permissionsFile struct {
	Permissions permissionRules `json:"permissions"`
}

// permissionsSeed is added once: the rules are the user's from then on.
func (a Adapter) permissionsSeed(deny content.Deny) (plan.Desired, error) {
	data, err := json.MarshalIndent(permissionsFile{permissionRules{Deny: deny.Rules()}}, "", "  ")
	if err != nil {
		return plan.Desired{}, err
	}
	seed := file("permissions", permissionsPath(a.Dir), string(data)+"\n")
	seed.SeedIf = func([]byte) bool { return true }
	return seed, nil
}

// readPermissions returns the rules of the file in dir. One without a deny list is an error, since its rules
// would be ignored in silence.
func readPermissions(dir string) (permissionRules, error) {
	data, err := os.ReadFile(permissionsPath(dir))
	if err != nil {
		return permissionRules{}, err
	}
	var f permissionsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return permissionRules{}, err
	}
	if f.Permissions.Deny == nil {
		return f.Permissions, errors.New("it has no permissions.deny list")
	}
	return f.Permissions, nil
}

// unusable says what applies while the file in dir cannot be read, and what fixes it.
func unusable(dir string, err error) (problem, remedy string) {
	return fmt.Sprintf("the permission rules in %s cannot be used (%v), so Bushi's base rules apply instead", permissionsPath(dir), err),
		`fix that file, or write {"permissions":{"deny":[]}} in it to have no rules`
}

func (a Adapter) permissionsFinding() check.Finding {
	const id = "pi-permissions"
	rules, err := readPermissions(a.Dir)
	if err != nil {
		problem, remedy := unusable(a.Dir, err)
		return finding(id, check.Warn, problem, remedy)
	}
	if n := len(rules.Allow); n > 0 {
		return finding(id, check.Warn, fmt.Sprintf("%s has %d allow rules, which have no effect: on Pi every call that no deny or ask rule matches runs", permissionsPath(a.Dir), n), "remove them, or write a deny or ask rule for what must not run by itself")
	}
	return finding(id, check.OK, fmt.Sprintf("%d deny rules and %d ask rules apply in Pi", len(rules.Deny), len(rules.Ask)), "")
}

// ruleTools names Pi's tools, and pi-web-access's, as Claude Code's rules do; any other keeps its own name.
var ruleTools = map[string]string{
	"bash": "Bash", backgroundTool: "Bash", "powershell": "PowerShell", "read": "Read", "grep": "Grep", "find": "Glob", "ls": "LS", "edit": "Edit", "write": "Write",
	"web_search": "WebSearch", "source_check": "WebSearch", "fetch_content": "WebFetch",
}

// CheckPermissions refuses a tool call that a deny rule matches or that would change the rules themselves or
// Bushi's package, and refused reports whether it did; d holds a question for one that an ask rule matches. notice tells the user when their rules cannot be read.
func CheckPermissions(e agents.Event) (d agents.Decision, refused bool, notice string) {
	home, _ := os.UserHomeDir()
	c := call{e, ruleTools[e.ToolName], permission.Dirs{Cwd: e.Cwd, Home: home, Rules: e.StateDir, Agent: e.StateDir}}
	if c.tool == "" {
		c.tool = e.ToolName
	}
	if c.namesFileURL() {
		return refuse(e, "file-url-path", "its path is a file URL; run it again with a plain path"), true, ""
	}
	if _, denied := c.denied(ownRules(e.StateDir)); denied {
		return refuse(e, "bushi-state", "it would change the permission rules or Bushi's own package, which only the user and Bushi's commands change: leave them as they are and tell the user what should change"), true, ""
	}
	source := permissionsPath(e.StateDir)
	rules, err := readPermissions(e.StateDir)
	if err != nil {
		problem, remedy := unusable(e.StateDir, err)
		notice, source = "bushi: "+problem+": "+remedy, "Bushi's base rules"
		rules.Deny = content.BaseDeny().Rules()
	}
	if rule, denied := c.denied(rules.Deny); denied {
		return refuse(e, "permission-rule", fmt.Sprintf("the rule %s of %s denies it. Do not look for another way to do the same: tell the user, who can change the rule", rule, source)), true, notice
	}
	if rule, asked := c.denied(rules.Ask); asked {
		return c.ask(fmt.Sprintf("The rule %s of %s asks before it runs.", rule, permissionsPath(e.StateDir)), notice)
	}
	return agents.Decision{}, false, notice
}

// ownRules protect what decides what Pi may run.
func ownRules(dir string) []string {
	own := regexp.MustCompile(`[\\*?\[]`).ReplaceAllString(filepath.Join(dir, "bushi"), `\$0`)
	return []string{"Edit(/" + own + "/permissions.json)", "Edit(/" + own + "/package/**)"}
}

// call is a tool call as the rules see it.
type call struct {
	agents.Event
	tool string
	dirs permission.Dirs
}

func (c call) denied(rules []string) (rule string, denied bool) {
	switch c.tool {
	case "Bash":
		if rule, denied := permission.DeniedCommand(rules, c.Tool.Command, c.dirs); denied || c.ToolName != backgroundTool {
			return rule, denied
		}
		// Its own name lets a rule deny only what runs in the background.
		return permission.DeniedTool(rules, c.ToolName)
	case "Read", "Grep", "Glob", "LS", "Edit", "Write":
		for _, path := range c.paths() {
			if rule, denied := permission.DeniedFile(rules, c.tool, path, c.dirs); denied {
				return rule, true
			}
		}
		return permission.DeniedTool(rules, c.tool)
	case "WebFetch":
		for _, address := range c.addresses() {
			if rule, denied := permission.DeniedURL(rules, address); denied {
				return rule, true
			}
			// pi-web-access also reads videos of this machine, by path or file URL.
			if local := localFile(address); local != "" {
				if rule, denied := permission.DeniedFile(rules, "Read", local, c.dirs); denied {
					return rule, true
				}
			}
		}
		return permission.DeniedTool(rules, c.tool)
	}
	for _, rule := range rules {
		// Pi writes the server and tool names of MCP with _ for any other character.
		name := rule
		if strings.HasPrefix(rule, "mcp__") {
			name = mcpCharacters.ReplaceAllString(rule, "_")
		}
		if _, denied := permission.DeniedTool([]string{name}, c.tool); denied {
			return rule, true
		}
	}
	return "", false
}

// localFile is the file of this machine an address names, by path or file URL, empty when it names none.
func localFile(address string) string {
	// Node drops tabs and line breaks from a URL and takes a backslash for a slash.
	spelled := strings.NewReplacer("\t", "", "\n", "", "\r", "", `\`, "/").Replace(strings.TrimSpace(address))
	if u, err := url.Parse(spelled); err == nil && u.Scheme == "file" {
		return u.Path
	}
	if strings.Contains(address, "://") {
		return ""
	}
	return address
}

var mcpCharacters = regexp.MustCompile(`[^A-Za-z0-9_*()]`)

// text is the string the call gives for key, empty when it gives none.
func (c call) text(key string) string {
	s, _ := field(c.RawTool, key)
	return s
}

// paths are the files the call names. A search names its directory, the session's by default, and what its
// filter spells out.
func (c call) paths() []string {
	path := toolPath(c.text("path"))
	var filter string
	switch c.tool {
	case "Grep":
		filter = c.text("glob")
	case "Glob":
		filter = c.text("pattern")
	case "LS":
	default:
		return []string{path}
	}
	if path == "" {
		path = "."
	}
	// A filter that starts with ! leaves files out.
	if filter == "" || filter[0] == '!' {
		return []string{path}
	}
	return []string{path, path + "/" + strings.TrimPrefix(filter, "**/")}
}

func (c call) addresses() []string {
	var many []string
	_ = json.Unmarshal(c.RawTool["urls"], &many)
	return append(many, c.text("url"))
}

// namesFileURL reports a file tool's path that is a file URL: Pi resolves those by Node's URL rules, which name
// one file in too many ways for the rules and guards to follow. It matches more than Pi's own test, any case and
// leading spaces.
func (c call) namesFileURL() bool {
	switch c.tool {
	case "Read", "Grep", "Glob", "LS", "Edit", "Write":
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(toolPath(c.text("path")))), "file:")
	}
	return false
}

// ask makes the call wait for the user, for the reason why, unless they allowed the same for this session.
func (c call) ask(why, notice string) (d agents.Decision, refused bool, _ string) {
	rule := c.sessionRule()
	if rule != "" && slices.Contains(c.SessionRules, rule) {
		return agents.Decision{}, false, notice
	}
	if c.NoScreen {
		return refuse(c.Event, "permission-ask", "it needs the user's permission, and there is no screen to ask them on. "+why+" Do not look for another way to do the same: tell the user"), true, notice
	}
	return agents.Decision{Question: &agents.Question{
		Text:    fmt.Sprintf("Allow %s?\n\n%s\n\n%s", visible(c.ToolName), visible(c.shown()), visible(why)),
		Rule:    rule,
		Refusal: "bushi: this call was not run: the user refused it. Do not look for another way to do the same: ask them what to do instead",
	}}, false, notice
}

// shown is what the user reads of the call: its whole command or path, or all of its input.
func (c call) shown() string {
	switch c.tool {
	case "Bash", "PowerShell":
		return c.Tool.Command
	case "Read", "Edit", "Write":
		path := toolPath(c.text("path"))
		if real := permission.Resolve(path, c.dirs); real != filepath.Join(c.Cwd, path) && real != filepath.Clean(path) {
			return path + " (leads to " + real + ")"
		}
		return path
	}
	var input bytes.Buffer
	encoder := json.NewEncoder(&input)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(c.RawTool)
	return strings.TrimSpace(input.String())
}

var plainAddress = regexp.MustCompile(`^https?://([a-z0-9.-]+)(?:[/?#]|$)`)

// sessionRule is what allowing the call for the whole session allows, empty when the user could not read all of it in
// one line: a call is compared with it as text, so it covers this command or file, and never more.
func (c call) sessionRule() (rule string) {
	switch c.tool {
	case "Bash":
		missing, _ := permission.AllowedCommand(nil, c.Tool.Command, c.dirs)
		for i, part := range missing {
			missing[i] = "Bash(" + part + ")"
		}
		// What no rule could allow changes what later commands do.
		if _, allowed := permission.AllowedCommand(missing, c.Tool.Command, c.dirs); allowed {
			rule = c.tool + "(" + c.Tool.Command + ")"
			if c.ToolName == backgroundTool {
				rule = c.ToolName + "(" + c.Tool.Command + ")"
			}
		}
	case "Read":
		rule = "Read(/" + permission.Resolve(toolPath(c.text("path")), c.dirs) + ")"
	case "Edit", "Write":
		if path := toolPath(c.text("path")); !permission.Protected(path, c.dirs) {
			rule = c.tool + "(/" + permission.Resolve(path, c.dirs) + ")"
		}
	case "WebFetch":
		if addresses := c.addresses(); len(addresses) == 2 && addresses[0] == "" || len(addresses) == 1 {
			if m := plainAddress.FindStringSubmatch(addresses[len(addresses)-1]); m != nil {
				rule = "WebFetch(domain:" + m[1] + ")"
			}
		}
	case "Grep", "Glob", "LS", "PowerShell":
	default:
		rule = c.ToolName
	}
	if rule != visible(rule) || strings.Contains(rule, "\n") {
		return ""
	}
	return rule
}

// visible writes out the characters a terminal obeys or hides, so what the user reads is what would run.
func visible(text string) string {
	var b strings.Builder
	for _, r := range text {
		blank := r == '\u2800' || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
		if r == '\n' || unicode.IsPrint(r) && !blank {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "\\u%04x", r)
		}
	}
	return b.String()
}
