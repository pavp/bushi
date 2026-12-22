// Package permission matches tool calls against deny rules written in Claude Code's rule syntax
// (https://code.claude.com/docs/en/permissions.md).
package permission

import (
	"regexp"
	"slices"
	"strings"
)

// DeniedCommand returns the first of rules that refuses a Bash command. Like Claude Code's, a rule matches how a
// command is written, not the program it runs: /bin/rm, sh -c 'rm x' and git -C . push stay outside rules for
// rm and git push.
func DeniedCommand(rules []string, command string) (rule string, denied bool) {
	forms, unread := commandForms(command)
	for _, rule := range rules {
		name, specifier, ok := splitRule(rule)
		if !ok || !regexp.MustCompile("^"+wildcard(name)+"$").MatchString("Bash") {
			continue
		}
		if specifier == "" || specifier == "*" {
			return rule, true
		}
		pattern := commandPattern(unquote(specifier))
		if slices.ContainsFunc(forms, regexp.MustCompile("(?s)^"+pattern+"$").MatchString) ||
			slices.ContainsFunc(unread, regexp.MustCompile("(?s)^(.* )?"+pattern+"$").MatchString) {
			return rule, true
		}
	}
	return "", false
}

var ruleForm = regexp.MustCompile(`(?s)^([^()]+)(?:\((.*)\))?$`)

// splitRule reads a rule written Tool or Tool(specifier).
func splitRule(rule string) (tool, specifier string, ok bool) {
	m := ruleForm.FindStringSubmatch(strings.TrimSpace(rule))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

func wildcard(pattern string) string {
	return strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*")
}

// commandPattern reads a trailing " *", or ":*", as optional when it is the only wildcard: ls * matches ls too.
func commandPattern(specifier string) string {
	if prefix, ok := strings.CutSuffix(specifier, ":*"); ok {
		specifier = prefix + " *"
	}
	if prefix, ok := strings.CutSuffix(specifier, " *"); ok && !strings.Contains(prefix, "*") {
		return regexp.QuoteMeta(prefix) + "( .*)?"
	}
	return wildcard(specifier)
}

// unquote drops the quotes and backslashes of a rule, as the shell does with those of the command it describes.
func unquote(s string) string {
	var out strings.Builder
	quote := rune(0)
	escaped := false
	for _, ch := range s {
		switch {
		case escaped:
			out.WriteRune(ch)
			escaped = false
		case ch == '\\' && quote != '\'':
			escaped = true
		case ch == quote:
			quote = 0
		case quote == 0 && (ch == '\'' || ch == '"'):
			quote = ch
		default:
			out.WriteRune(ch)
		}
	}
	return out.String()
}

// commandForms returns every text a rule may match in command: each simple command, its words joined by one
// space, and what is left of it as each wrapper is taken off. In the unread texts, which come from what the
// parser could not read, a command may start at any word.
func commandForms(command string) (forms, unread []string) {
	commands, rest := shellCommands(command)
	for _, words := range commands {
		for ; len(words) > 0; words = unwrap(words) {
			forms = append(forms, strings.Join(words, " "))
		}
	}
	for _, part := range strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(";&|<>\n(){}`", r) }) {
		unread = append(unread, strings.Join(strings.Fields(unquote(part)), " "))
	}
	return forms, unread
}

var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\[[^\]]*\])?\+?=`)

// wrappers are the commands that run their operands as a command, with their options that take a value apart.
// Claude Code's documentation leaves env out, but its deny rules look through it.
var wrappers = map[string][]string{
	"timeout": {"-k", "--kill-after", "-s", "--signal"},
	"time":    nil,
	"nice":    {"-n", "--adjustment"},
	"nohup":   nil,
	"stdbuf":  {"-i", "--input", "-o", "--output", "-e", "--error"},
	"command": nil,
	"builtin": nil,
	"noglob":  nil,
	"xargs":   nil,
	"env":     {"-u", "--unset", "-C", "--chdir"},
}

// unwrap returns the command words run once their leading assignment or wrapper is taken off, or nil when
// they have none.
func unwrap(words []string) []string {
	name, rest := words[0], words[1:]
	if assignment.MatchString(name) || name == "--" {
		return rest
	}
	values, ok := wrappers[name]
	if !ok {
		return nil
	}
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		option := rest[0]
		rest = rest[1:]
		if option == "--" {
			break
		}
		// xargs with options is not looked through, and command -v only looks a name up.
		if name == "xargs" || name == "command" && strings.ContainsAny(option, "vV") {
			return nil
		}
		if slices.Contains(values, option) {
			rest = rest[min(1, len(rest)):]
		}
	}
	if name == "timeout" {
		rest = rest[min(1, len(rest)):]
	}
	return rest
}
