package pi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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
	// DefaultMode is the mode new sessions start in, bypassPermissions when empty.
	DefaultMode string `json:"defaultMode,omitempty"`
}

const (
	askMode    = "default"
	editMode   = "acceptEdits"
	refuseMode = "dontAsk"
	bypassMode = "bypassPermissions"
)

// mode is the permission mode of the rules; known is false for one Pi does not have, which asks.
func (r permissionRules) mode() (mode string, known bool) {
	switch r.DefaultMode {
	case "":
		return bypassMode, true
	case askMode, editMode, refuseMode, bypassMode:
		return r.DefaultMode, true
	}
	return askMode, false
}

type permissionsFile struct {
	Permissions *permissionRules `json:"permissions"`
}

var errNoDeny = errors.New("it has no permissions.deny list")

// broken reports whether err leaves unknown which mode the user chose.
func broken(err error) bool {
	return err != nil && !errors.Is(err, errNoDeny) && !errors.Is(err, fs.ErrNotExist)
}

// permissionsSeed is added once: the rules are the user's from then on.
func (a Adapter) permissionsSeed(deny content.Deny) (plan.Desired, error) {
	data, err := json.MarshalIndent(permissionsFile{&permissionRules{Deny: deny.Rules()}}, "", "  ")
	if err != nil {
		return plan.Desired{}, err
	}
	seed := file("permissions", permissionsPath(a.Dir), string(data)+"\n")
	seed.SeedIf = func([]byte) bool { return true }
	return seed, nil
}

// readPermissions returns the rules of the file in dir. One without a deny list is an error, since its rules
// would be ignored in silence. The mode of one that cannot be read asks.
func readPermissions(dir string) (permissionRules, error) {
	data, err := os.ReadFile(permissionsPath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return permissionRules{}, err
	}
	var f permissionsFile
	if err == nil {
		err = json.Unmarshal(data, &f)
	}
	if err == nil && f.Permissions == nil {
		err = errors.New("it has no permissions")
	}
	if err != nil {
		return permissionRules{DefaultMode: askMode}, err
	}
	if f.Permissions.Deny == nil {
		return *f.Permissions, errNoDeny
	}
	return *f.Permissions, nil
}

// unusable says what applies while the file in dir cannot be read, and what fixes it.
func unusable(dir string, err error) (problem, remedy string) {
	asks := ""
	if broken(err) {
		asks = ", and a session that has no mode yet asks as in default mode"
	}
	return fmt.Sprintf("the permission rules in %s cannot be used (%v), so Bushi's base rules apply instead%s", permissionsPath(dir), err, asks),
		`fix that file, or write {"permissions":{"deny":[]}} in it to have no rules`
}

func (a Adapter) permissionsFinding() check.Finding {
	const id = "pi-permissions"
	rules, err := readPermissions(a.Dir)
	if err != nil {
		problem, remedy := unusable(a.Dir, err)
		return finding(id, check.Warn, problem, remedy)
	}
	mode, known := rules.mode()
	if !known {
		return finding(id, check.Warn, fmt.Sprintf("%s has defaultMode %q, which Pi does not have, so it asks as in default mode", permissionsPath(a.Dir), rules.DefaultMode), "use default, acceptEdits, dontAsk or bypassPermissions")
	}
	for _, list := range []struct {
		name  string
		rules []string
	}{{"deny", rules.Deny}, {"ask", rules.Ask}, {"allow", rules.Allow}} {
		for _, rule := range list.rules {
			if problem := ruleProblem(list.name, rule); problem != "" {
				return finding(id, check.Warn, fmt.Sprintf("the %s rule %s of %s has no effect: %s", list.name, rule, permissionsPath(a.Dir), problem), "correct it or remove it")
			}
		}
	}

	if mode != bypassMode {
		return finding(id, check.OK, fmt.Sprintf("Pi starts in %s mode, with %d deny, %d ask and %d allow rules", mode, len(rules.Deny), len(rules.Ask), len(rules.Allow)), "")
	}
	if n := len(rules.Allow); n > 0 {
		return finding(id, check.Warn, fmt.Sprintf("%s has %d allow rules, which have no effect in bypassPermissions mode: every call that no deny or ask rule matches runs", permissionsPath(a.Dir), n), "remove them, or set permissions.defaultMode to a mode that asks")
	}
	return finding(id, check.OK, fmt.Sprintf("%d deny rules and %d ask rules apply in Pi", len(rules.Deny), len(rules.Ask)), "")
}

// ruleTools names Pi's tools, and pi-web-access's, as Claude Code's rules do; any other keeps its own name.
var ruleTools = map[string]string{
	"bash": "Bash", backgroundTool: "Bash", "powershell": "PowerShell", "read": "Read", "grep": "Grep", "find": "Glob", "ls": "LS", "edit": "Edit", "write": "Write",
	"web_search": "WebSearch", "source_check": "WebSearch", "fetch_content": "WebFetch",
}

// CheckPermissions refuses a tool call that a deny rule matches or that would change the rules themselves or
// Bushi's package, and refused reports whether it did; d holds a question for
// one that an ask rule or the mode asks about. notice tells the user when their rules cannot be read.
func CheckPermissions(e agents.Event) (d agents.Decision, refused bool, notice string) {
	home, _ := os.UserHomeDir()
	c := call{e, ruleTools[e.ToolName], permission.Dirs{Cwd: e.Cwd, Home: home, Rules: e.StateDir, Agent: e.StateDir}}
	if e.Tool.AgentID != "" {
		c.tool = "Agent"
	}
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
	if e.PermissionMode != "" {
		rules.DefaultMode = e.PermissionMode
	}
	mode, _ := rules.mode()
	if rule, asked := c.denied(rules.Ask); asked {
		return c.ask(mode, c.exactRule(), fmt.Sprintf("The rule %s of %s asks before it runs.", rule, permissionsPath(e.StateDir)), notice)
	}
	c.dirs.AcceptEdits = mode == editMode
	allow := slices.Concat(rules.Allow, c.SessionRules)
	if mode == bypassMode || c.free(allow) {
		return agents.Decision{}, false, notice
	}
	return c.ask(mode, c.wideRules(allow), fmt.Sprintf("Pi is in %s mode, which does not run it by itself.", mode), notice)
}

// StartMode is the mode a session starts in, empty with a notice for the user when their file cannot be read.
func StartMode(dir string) (mode, notice string) {
	rules, err := readPermissions(dir)
	if broken(err) {
		problem, remedy := unusable(dir, err)
		return "", "bushi: " + problem + ": " + remedy
	}
	mode, _ = rules.mode()
	return mode, ""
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
	case "Agent":
		if rule, denied := permission.DeniedTool(rules, c.tool); denied {
			return rule, true
		}
		return permission.DeniedTool(rules, c.ToolName)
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
	path := c.text("path")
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
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.text("path"))), "file:")
	}
	return false
}

// ask makes the call wait for the user, for the reason why, unless they allowed rule for this session. A mode that
// does not ask refuses it.
func (c call) ask(mode, rule, why, notice string) (d agents.Decision, refused bool, _ string) {
	if mode == refuseMode {
		return refuse(c.Event, "permission-mode", "Pi is in dontAsk mode, which refuses what it would ask about in default mode, unless an allow rule of permissions.json covers it. Do not look for another way to do the same: tell the user"), true, notice
	}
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
		path := c.text("path")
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

// exactRule is what allowing a call that an ask rule matches allows for the session, empty when the user could not read
// all of it in one line or it would be read as a pattern: it covers this command or file, and never more.
func (c call) exactRule() (rule string) {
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
		rule = "Read(/" + permission.Resolve(c.text("path"), c.dirs) + ")"
	case "Edit", "Write":
		if path := c.text("path"); !permission.Protected(path, c.dirs) {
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
	if rule != visible(rule) || strings.ContainsAny(rule, "\n*?[\\") {
		return ""
	}
	return rule
}

// free reports whether the call runs in a mode that asks: it only reads what the session works with, or rules allow it.
func (c call) free(rules []string) bool {
	switch c.tool {
	case "Bash":
		_, allowed := permission.AllowedCommand(rules, c.Tool.Command, c.dirs)
		return allowed
	case "Read", "Grep", "Glob", "LS":
		return !slices.ContainsFunc(c.paths(), func(path string) bool { return !c.readable(rules, path) })
	case "Edit", "Write":
		return permission.AllowedFile(rules, c.tool, c.text("path"), c.dirs)
	case "WebFetch":
		addresses := slices.DeleteFunc(c.addresses(), func(address string) bool { return address == "" })
		return len(addresses) > 0 && !slices.ContainsFunc(addresses, func(address string) bool {
			if local := localFile(address); local != "" {
				return !c.readable(rules, local)
			}
			return !permission.AllowedURL(rules, address)
		})
	case "bash_output", "kill_shell", "get_search_content", "codemode":
		// They follow what an earlier call was let do, or make calls that are checked one by one.
		return true
	case "Agent":
		// So are those of an agent of Bushi's; another extension's tool of that name checks nothing.
		if c.Tool.AgentID != "" {
			return true
		}
	}
	return slices.ContainsFunc(rules, func(rule string) bool {
		if strings.HasPrefix(rule, "mcp__") {
			rule = mcpCharacters.ReplaceAllString(rule, "_")
		}
		return permission.AllowedTool([]string{rule}, c.tool)
	})
}

// readable reports whether a file is read without asking: one of the working directory, of the skills Pi loads by
// reading them, or a log of a background command, besides what rules allow.
func (c call) readable(rules []string, path string) bool {
	clean := filepath.Clean(path)
	for _, dir := range []string{filepath.Join(c.StateDir, "skills"), filepath.Join(c.StateDir, "npm"), filepath.Join(c.StateDir, "bushi", "package"), filepath.Join(c.dirs.Home, ".agents", "skills")} {
		if strings.HasPrefix(clean, dir+"/") {
			return true
		}
	}
	tool := c.tool
	if tool == "WebFetch" {
		tool = "Read"
	}
	log, _ := filepath.Match(filepath.Join(permission.Resolve(os.TempDir(), c.dirs), "bushi-jobs-*", "*.log"), permission.Resolve(path, c.dirs))
	return log || permission.InWorkingDir(path, c.dirs) || permission.AllowedFile(rules, tool, path, c.dirs)
}

// widened are the programs whose commands a session's answer covers with any arguments: up to the subcommand, or for the
// ones without any, the name.
var widened = regexp.MustCompile(`^(?:(?:(?:npm|pnpm|yarn|bun) run|npx|npm|pnpm|yarn|bun|git|gh|go|cargo|make|just|pip|uv|poetry|bundle|rake|mix|dotnet|swift|composer|mvn|gradle|\./gradlew) [a-z][\w:-]*|` +
	`pytest|tsc|eslint|prettier|jest|vitest|ruff|mypy|gofmt)(?: |$)`)

// wideRules is what allowing a call the mode asks about allows for the session, one rule a line, empty when no rule
// the user can read would let the same call run.
func (c call) wideRules(allow []string) string {
	var rules []string
	switch c.tool {
	case "Bash":
		missing, _ := permission.AllowedCommand(allow, c.Tool.Command, c.dirs)
		command := strings.ReplaceAll(c.Tool.Command, "||", "")
		for _, part := range missing {
			program := strings.TrimSpace(widened.FindString(part))
			at := strings.LastIndex(command, program)
			// The rule would not show what the command reads, which may be a program.
			if at < 0 || strings.Contains(command, "<") || strings.Contains(command[:at], "|") || program == "" && strings.ContainsAny(command, "*|") {
				return ""
			}
			if program != "" {
				part = program + " *"
			}
			rules = append(rules, "Bash("+part+")")
		}
	case "Read", "Grep", "Glob", "LS", "Edit", "Write":
		dir := permission.Resolve(c.paths()[0], c.dirs)
		if c.tool == "Read" || c.tool == "Edit" || c.tool == "Write" {
			dir = filepath.Dir(dir)
		}
		kind := "Read"
		if c.tool == "Edit" || c.tool == "Write" {
			kind = "Edit"
			if permission.InWorkingDir(dir, c.dirs) {
				dir = permission.Resolve(".", c.dirs)
			}
		}
		if strings.HasPrefix(permission.Resolve(c.dirs.Home, c.dirs)+"/", strings.TrimSuffix(dir, "/")+"/") || strings.ContainsAny(dir, `*?[\!`) {
			return ""
		}
		rules = []string{kind + "(/" + dir + "/**)"}
	case "WebFetch":
		for _, address := range c.addresses() {
			if m := plainAddress.FindStringSubmatch(address); m != nil {
				rules = append(rules, "WebFetch(domain:"+m[1]+")")
			}
		}
	case "PowerShell":
	default:
		rules = []string{c.tool}
	}
	joined := strings.Join(rules, "\n")
	if joined != visible(joined) || strings.Count(joined, "\n") != max(len(rules)-1, 0) || !c.free(slices.Concat(allow, rules)) {
		return ""
	}
	return joined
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
