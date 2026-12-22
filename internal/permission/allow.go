package permission

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

// maxCommand is the length in characters past which Claude Code asks about any command.
const maxCommand = 10000

// AllowedCommand reports whether allow rules let a Bash command run without asking. Where DeniedCommand errs towards
// matching, it errs towards asking: every simple command in it must match a rule or be readOnly, which gets the words
// of one, quotes, safe variables and wrappers removed; a nil readOnly accepts none. missing holds the source of each
// part no rule allows, a file redirection as its operator and target, or the whole command when it cannot be read.
func AllowedCommand(rules []string, command string, readOnly func(words []string) bool) (missing []string, allowed bool) {
	if utf8.RuneCountInString(command) > maxCommand {
		return []string{command}, false
	}
	specifiers, all := allowRules(rules)
	ask := func(part string) {
		if !slices.Contains(missing, part) {
			missing = append(missing, part)
		}
	}
	commands := 0
	timed := map[syntax.Command]bool{}
	_, ok := walkScript(command, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Redirect:
			if target := redirectTarget(command, n); target != "" {
				ask(target)
			}
		case *syntax.TimeClause:
			if n.Stmt != nil {
				timed[n.Stmt.Cmd] = true
			}
		case *syntax.CallExpr:
			commands++
			if !all && !allowedWords(specifiers, commandWords(command, n), len(n.Assigns), timed[n], slices.ContainsFunc(n.Args, expands), readOnly) {
				ask(source(command, n))
			}
		case *syntax.DeclClause:
			commands++
			if !all && !allowedWords(specifiers, commandWords(command, n), len(n.Assigns), timed[n], false, readOnly) {
				ask(source(command, n))
			}
		case *syntax.LetClause:
			commands++
			if !all {
				ask(source(command, n))
			}
		case *syntax.WordIter:
			if !all && exportedName.MatchString(n.Name.Value) {
				ask("for " + source(command, n))
			}
		default:
			if !all && hidesEffect(command, n) {
				ask(source(command, n))
			}
		}
		return true
	})
	if !ok || commands == 0 {
		return []string{command}, false
	}
	return missing, len(missing) == 0
}

type allowRule struct {
	pattern *regexp.Regexp
	exact   bool
}

// allowRules returns the rules that name some Bash commands, and whether one of them names all.
func allowRules(rules []string) (specifiers []allowRule, all bool) {
	for _, rule := range rules {
		if rule = strings.TrimSpace(rule); rule == "Bash" || rule == "Bash(*)" {
			return nil, true
		}
		if name, specifier, ok := splitRule(rule); ok && name == "Bash" && specifier != "" {
			pattern := regexp.MustCompile("(?s)^(?:" + commandPattern(ruleWords(specifier)) + ")$")
			specifiers = append(specifiers, allowRule{pattern, !strings.Contains(specifier, "*")})
		}
	}
	return specifiers, false
}

// safeVariable matches an assignment that cannot change which program runs or what it executes.
var safeVariable = regexp.MustCompile("^(?:NODE_ENV|RUST_BACKTRACE|RUST_LOG|GOOS|GOARCH|CGO_ENABLED|GO111MODULE|GOEXPERIMENT|" +
	"PYTHONUNBUFFERED|PYTHONDONTWRITEBYTECODE|LANG|LANGUAGE|LC_ALL|LC_CTYPE|LC_TIME|CHARSET|TERM|COLORTERM|NO_COLOR|FORCE_COLOR|" +
	"TZ|LS_COLORS|LSCOLORS|GREP_COLORS?|GCC_COLORS|TIME_STYLE|BLOCK_?SIZE)=")

// Variables that change how the shell finds, splits or loads what it runs.
const shellVariables = `(?:PATH|IFS|CDPATH|GLOBIGNORE|BASH_ENV|BASHOPTS|SHELLOPTS|PS4|PROMPT_COMMAND|LD_\w+|DYLD_\w+)\b`

var (
	setsShell = regexp.MustCompile("^" + shellVariables)
	// setters are the builtins that set the variables their operands name. Bash runs a substitution in an index
	// even when it is quoted, and -v takes a name in printf and test.
	setters = []string{"[", "declare", "export", "getopts", "local", "mapfile", "printf", "read", "readarray", "readonly", "test",
		"typeset", "unset", "wait"}
	setsOperand = regexp.MustCompile(`^(?:-v|\w+\[|(?:-\w*)?` + shellVariables + ")")
	// A loop sets a variable that is already exported for every program in it, and no rule sees its value.
	exportedName = regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`)
)

// allowedWords reports whether a rule or readOnly allows one simple command, given its words with the assignments
// first. expanding is whether the shell may turn one of its words into others.
func allowedWords(rules []allowRule, words []string, assigns int, timed, expanding bool, readOnly func([]string) bool) bool {
	if slices.ContainsFunc(words[:assigns], setsShell.MatchString) {
		return false
	}
	forms := []string{strings.Join(words, " ")}
	if timed {
		forms = append(forms, "time "+forms[0])
	}
	safe := 0
	for safe < assigns && safeVariable.MatchString(words[safe]) {
		safe++
		forms = append(forms, strings.Join(words[safe:], " "))
	}
	run := words[assigns:]
	for next := run; len(next) > 0; next = unwrapAllowed(run) {
		run = next
		// Joined by spaces, a quoted name such as 'npm test' or 'A=b' would read as other words.
		if len(forms) > maxWrappers || strings.ContainsAny(run[0], " \t\n") || assignment.MatchString(run[0]) {
			return false
		}
		if safe == assigns {
			forms = append(forms, strings.Join(run, " "))
		}
	}
	if len(run) > 0 && slices.Contains(setters, run[0]) && slices.ContainsFunc(run[1:], setsOperand.MatchString) {
		return false
	}
	exactOnly := len(run) > 0 && needsExactRule(run, expanding)
	if slices.ContainsFunc(rules, func(r allowRule) bool {
		return (r.exact || !exactOnly) && slices.ContainsFunc(forms, r.pattern.MatchString)
	}) {
		return true
	}
	return readOnly != nil && len(run) > 0 && safe == assigns && !exactOnly && !slices.Contains(run, xargsInput) && readOnly(run)
}

// xargsInput stands for the operands xargs adds, so that an exact rule does not match without them.
const xargsInput = "$stdin"

// wrapperOption is an option or value of a wrapper that the shell cannot expand into more words.
var wrapperOption = regexp.MustCompile(`^[A-Za-z0-9_.+=-]+$`)

// unwrapAllowed is unwrap for the wrappers allow rules look through: no path, no env and no xargs with options.
func unwrapAllowed(words []string) []string {
	name, rest := words[0], unwrap(words)
	if len(rest) == 0 || name == "env" || name == "--" || strings.Contains(name, "/") {
		return nil
	}
	for _, option := range words[1 : len(words)-len(rest)] {
		// The time program writes a file with -o.
		if name == "xargs" || name == "time" && option != "-p" || !wrapperOption.MatchString(option) {
			return nil
		}
	}
	if name == "xargs" {
		return slices.Concat(rest, []string{xargsInput})
	}
	return rest
}

var findActions = []string{"-exec", "-execdir", "-ok", "-okdir", "-delete", "-rm", "-fprint", "-fprint0", "-fprintf", "-fls", "-files0-from"}

// needsExactRule reports whether words run another command or change files in a way a rule with a wildcard does not
// show: an exec wrapper, or find with an action or with a word that may expand to one.
func needsExactRule(words []string, expanding bool) bool {
	switch path.Base(words[0]) {
	case "watch", "setsid", "ionice", "flock":
		return true
	case "find":
		return expanding || slices.ContainsFunc(words, func(w string) bool { return w == xargsInput || slices.Contains(findActions, w) })
	}
	return false
}

// expands reports whether the shell, or an escape wordText leaves as written, may make something else of w.
func expands(w *syntax.Word) bool {
	return slices.ContainsFunc(w.Parts, func(part syntax.WordPart) bool {
		switch part := part.(type) {
		case *syntax.Lit:
			return strings.ContainsAny(part.Value, "*?[{")
		case *syntax.SglQuoted:
			return part.Dollar && strings.Contains(part.Value, `\`)
		case *syntax.DblQuoted:
			return slices.ContainsFunc(part.Parts, func(inner syntax.WordPart) bool {
				_, literal := inner.(*syntax.Lit)
				return !literal
			})
		}
		return true
	})
}

// hidesEffect reports whether n may set a variable or run a command that its text does not show. Bash evaluates the
// value of a name in arithmetic, in ${!x} and in ${x@P}, commands included, so only plain numbers pass there.
func hidesEffect(script string, n syntax.Node) bool {
	names := func(expr syntax.Node) bool {
		return strings.ContainsAny(strings.TrimPrefix(source(script, expr), "$"), "$`_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	}
	switch n := n.(type) {
	case *syntax.CoprocClause:
		return true
	case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop:
		return names(n)
	case *syntax.Assign:
		return n.Index != nil
	case *syntax.ArrayElem:
		return n.Index != nil
	case *syntax.ParamExp:
		if n.Exp != nil && slices.Contains([]syntax.ParExpOperator{syntax.AssignUnset, syntax.AssignUnsetOrNull, syntax.OtherParamOps}, n.Exp.Op) {
			return true
		}
		return n.Excl || n.Index != nil && names(n.Index) ||
			n.Slice != nil && (n.Slice.Offset != nil && names(n.Slice.Offset) || n.Slice.Length != nil && names(n.Slice.Length))
	case *syntax.UnaryTest:
		return n.Op == syntax.TsVarSet || n.Op == syntax.TsRefVar
	case *syntax.BinaryTest:
		arithmetic := []syntax.BinTestOperator{syntax.TsEql, syntax.TsNeq, syntax.TsLeq, syntax.TsGeq, syntax.TsLss, syntax.TsGtr}
		return slices.Contains(arithmetic, n.Op) && (names(n.X) || names(n.Y))
	}
	return false
}

// redirectTarget returns the operator and the file of a redirection, or nothing when no file is behind it.
func redirectTarget(script string, r *syntax.Redirect) string {
	target := wordText(script, r.Word)
	switch {
	case r.N != nil && strings.HasPrefix(r.N.Value, "{"):
		// {name}> sets a variable.
		return r.N.Value + r.Op.String() + " " + target
	case target == "/dev/null", r.Op == syntax.Hdoc, r.Op == syntax.DashHdoc, r.Op == syntax.WordHdoc:
		return ""
	case (r.Op == syntax.DplIn || r.Op == syntax.DplOut) && target != "" && strings.Trim(target, "0123456789-") == "":
		return ""
	}
	return r.Op.String() + " " + target
}
