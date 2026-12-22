// Package permission matches tool calls against deny rules written in Claude Code's rule syntax
// (https://code.claude.com/docs/en/permissions.md).
package permission

import (
	"regexp"
	"slices"
	"strings"
)

// DeniedCommand returns the first of rules that refuses a Bash command, for its words or for a file it names. Like Claude Code's, a rule matches how a
// command is written, not the program it runs: /bin/rm, sh -c 'rm x' and git -C . push stay outside rules for
// rm and git push.
func DeniedCommand(rules []string, command string, dirs Dirs) (rule string, denied bool) {
	if rule, denied := DeniedTool(rules, "Bash"); denied {
		return rule, true
	}
	commands, uses, rest := shellCommands(command)
	if rule, denied := deniedFiles(rules, commands, uses, dirs); denied {
		return rule, true
	}
	forms, unread := commandForms(commands, rest)
	for _, rule := range rules {
		name, specifier, ok := splitRule(rule)
		if !ok || !regexp.MustCompile("^"+wildcard(name)+"$").MatchString("Bash") {
			continue
		}
		if specifier == command || slices.ContainsFunc(forms, regexp.MustCompile("(?s)^"+commandPattern(ruleWords(specifier))+"$").MatchString) {
			return rule, true
		}
		// A rule made only of shell operators has no words to look for.
		if words := plainWords(specifier); words != "" &&
			slices.ContainsFunc(unread, regexp.MustCompile("(?s)^(.* )?"+commandPattern(words)+"( .*)?$").MatchString) {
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

// unquote drops the quotes and backslashes of a text the parser gives no words for.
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

// maxWrappers bounds the forms of one command; what is left after them is matched as unread text.
const maxWrappers = 50

// commandForms returns every text a rule may match in a script: each simple command, its words joined by one
// space, and what is left of it as each wrapper is taken off. The unread texts come from rest, what the parser could
// not read: a rule matches one when its words appear anywhere in it.
func commandForms(commands [][]string, rest string) (forms, unread []string) {
	for _, words := range commands {
		for n := 0; len(words) > 0; words = unwrap(words) {
			if n++; n > maxWrappers {
				unread = append(unread, strings.Join(words, " "))
				break
			}
			forms = append(forms, strings.Join(words, " "))
		}
	}
	if rest != "" {
		// A backslash that ends a comment does not join the next line.
		unread = append(unread, plainWords(rest), plainWords(strings.ReplaceAll(rest, "\\\n", "\n")))
	}
	return forms, unread
}

var quoting = strings.NewReplacer("\\\n", "", `\`, "", "'", "", `"`, "")

// plainWords returns the words of a text that cannot be read as commands, without quotes or shell operators. It
// does not pair the quotes: an apostrophe in a comment would leave those after it in place.
func plainWords(text string) string {
	return strings.Join(strings.FieldsFunc(quoting.Replace(text), func(r rune) bool { return strings.ContainsRune(" \t\n;&|<>(){}`", r) }), " ")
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
