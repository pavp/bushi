package permission

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

// maxCommand is the length in characters past which Claude Code asks about any command.
const maxCommand = 10000

// AllowedCommand reports whether allow rules let a Bash command run without asking. Where DeniedCommand errs towards
// matching, it errs towards asking: every simple command in it must match a rule or only read in the
// working directory. missing holds the source of each
// part no rule allows, a file redirection as its operator and target, or the whole command when it cannot be read.
func AllowedCommand(rules []string, command string, dirs Dirs) (missing []string, allowed bool) {
	if utf8.RuneCountInString(command) > maxCommand {
		return []string{command}, false
	}
	specifiers, all := allowRules(rules)
	if !all && misreadText.MatchString(command) {
		return []string{command}, false
	}
	ask := func(part string) {
		if !slices.Contains(missing, part) {
			missing = append(missing, part)
		}
	}
	commands, places := 0, workingDirs(command, dirs)
	// A line is checked before it runs, so what it changes may lead later commands elsewhere.
	changes, moves, git := false, false, false
	check := func(words []string, unsure []bool, ruled bool) bool {
		git = git || path.Base(words[0]) == "git"
		if ruled {
			return path.Base(words[0]) != "tee" || teeStays(rules, words, unsure, places, dirs)
		}
		if readsOnly(words, unsure, places, dirs) {
			return true
		}
		edits := editsInside(words, unsure, places, dirs)
		changes, moves = changes || edits, moves || edits && words[0] == "mv"
		return edits
	}
	timed := map[syntax.Command]bool{}
	_, ok := walkScript(command, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Redirect:
			if target := redirectTarget(command, n); target != "" && !allowedRedirect(rules, command, n, dirs, !slices.Equal(places, []string{dirs.Cwd})) {
				ask(target)
			} else if target != "" && n.Op != syntax.RdrIn {
				changes = true
			}
			if !all && isHeredoc(n) && misreadHeredoc(command, n) {
				ask(n.Op.String() + source(command, n.Word))
			}
		case *syntax.TimeClause:
			if n.Stmt != nil {
				timed[n.Stmt.Cmd] = true
			}
		case *syntax.CallExpr:
			commands++
			if !all && !allowedWords(specifiers, commandWords(command, n), len(n.Assigns), timed[n], unsureWords(n), check) {
				ask(source(command, n))
			}
		case *syntax.DeclClause, *syntax.LetClause:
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
	_, err := os.Lstat(filepath.Join(dirs.Cwd, ".git"))
	if !ok || commands == 0 || moves && commands > 1 || changes && git && err != nil {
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
	setters     = []string{"[", "printf", "test", "unset", "wait"}
	setsOperand = regexp.MustCompile(`^(?:-v|\w+\[|(?:-\w*)?` + shellVariables + ")")
	// Bash runs a substitution held in what these set, when the variable is an integer or an array, and some are so by
	// themselves. No rule tells the safe uses apart.
	alwaysAsked = []string{"declare", "export", "getopts", "let", "local", "mapfile", "read", "readarray", "readonly", "typeset"}
	// A loop sets a variable that is already exported for every program in it, and no rule sees its value.
	exportedName = regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`)
)

// allowedWords reports whether a rule allows one simple command, given its words with the assignments first. unsure
// holds, for each word after them, whether the shell may make something else of it. check gets the words without
// wrappers: when ruled, it may still refuse what a rule allows, and otherwise it may allow what none does.
func allowedWords(rules []allowRule, words []string, assigns int, timed bool, unsure []bool, check func(words []string, unsure []bool, ruled bool) bool) bool {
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
		// Joined by spaces, a quoted name such as 'npm test' or 'A=b' would read as other words, and a name the shell
		// expands may be any command.
		if len(forms) > maxWrappers || strings.ContainsAny(run[0], " \t\n$`*?{") || assignment.MatchString(run[0]) ||
			slices.Contains(alwaysAsked, strings.ReplaceAll(run[0], `\`, "")) {
			return false
		}
		if safe == assigns {
			forms = append(forms, strings.Join(run, " "))
		}
	}
	added := slices.Contains(run, xargsInput)
	if len(run) > 0 {
		unsure = unsure[len(unsure)-len(slices.DeleteFunc(slices.Clone(run), func(w string) bool { return w == xargsInput })):]
		if setsVariable(run, unsure) {
			return false
		}
	}
	exactOnly := len(run) > 0 && needsExactRule(run, slices.Contains(unsure, true))
	if slices.ContainsFunc(rules, func(r allowRule) bool {
		return (r.exact || !exactOnly) && slices.ContainsFunc(forms, r.pattern.MatchString)
	}) {
		return len(run) == 0 || !(added && path.Base(run[0]) == "tee") && check(run, unsure, true)
	}
	return len(run) > 0 && safe == assigns && !exactOnly && !added && check(run, unsure, false)
}

// NeverAllowed reports whether a rule names a builtin that is asked about whatever the rules say.
func NeverAllowed(rule string) bool {
	name, specifier, _ := splitRule(rule)
	command, _, _ := strings.Cut(specifier, " ")
	return name == "Bash" && slices.Contains(alwaysAsked, command)
}

// setsVariable reports whether a builtin sets a variable it must not, or one that its words do not name.
func setsVariable(words []string, unsure []bool) bool {
	if !slices.Contains(setters, words[0]) {
		return false
	}
	if words[0] == "printf" {
		// After its format, printf only prints.
		unsure = unsure[:min(2, len(unsure))]
	}
	return slices.Contains(unsure[1:], true) || slices.ContainsFunc(words[1:], setsOperand.MatchString)
}

func unsureWords(n *syntax.CallExpr) (unsure []bool) {
	for _, w := range n.Args {
		unsure = append(unsure, expands(w))
	}
	return unsure
}

// xargsInput stands for the operands xargs adds, so that an exact rule does not match without them. No
// command holds it: misreadText refuses it.
const xargsInput = "\x00"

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
	case "watch", "setsid", "ionice", "flock", "hash":
		return true
	case "find":
		return expanding || slices.ContainsFunc(words, func(w string) bool { return w == xargsInput || slices.Contains(findActions, w) })
	}
	return false
}

// expands reports whether the shell may make something else of w than the text the rules are matched against.
func expands(w *syntax.Word) bool {
	return slices.ContainsFunc(w.Parts, func(part syntax.WordPart) bool {
		switch part := part.(type) {
		case *syntax.Lit:
			return strings.ContainsAny(part.Value, "*?[{")
		case *syntax.SglQuoted:
			return part.Dollar
		case *syntax.DblQuoted:
			return part.Dollar || slices.ContainsFunc(part.Parts, func(inner syntax.WordPart) bool {
				_, literal := inner.(*syntax.Lit)
				return !literal
			})
		}
		return true
	})
}

var (
	// misreadText is a line continued inside a word, which Bash joins before it looks for what the parser looks for, a
	// control character the parser takes for a blank, or $$ before what Bash 3.2 reads as a substitution or a quote.
	misreadText = regexp.MustCompile(`\S\\\n|[\x00-\x08\x0b-\x1f\x7f]|\$\$[^\w\s./:,;)"-]`)
	plainName   = regexp.MustCompile(`^\$(?:\w+|\{\w+\}|[@*#?$!-])$`)
	delimiter   = regexp.MustCompile(`^(?:\w+|'\w+'|"\w+"|\\\w+)$`)
	plainGlob   = regexp.MustCompile(`^.\([\w.|*?/-]*\)$`)
	expansion   = regexp.MustCompile("(?:^|[^\\\\])(?:\\$[({]|[<>]\\(|`)")
	// Bash 3.2, the one macOS has, finds the end of $(...) without knowing comments or these quotes.
	oddInside = regexp.MustCompile(`[\s;&|()]#|\$'`)
)

func isHeredoc(r *syntax.Redirect) bool { return r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc }

// misreadHeredoc reports whether Bash may end a heredoc before the parser does. The parser leaves a joined line that
// starts the text out of it.
func misreadHeredoc(script string, r *syntax.Redirect) bool {
	word := source(script, r.Word)
	if r.Hdoc == nil || !delimiter.MatchString(word) {
		return true
	}
	text := script[r.Word.End().Offset():r.Hdoc.End().Offset()]
	// The last line is the end the parser found.
	lines := strings.Split(text, "\n")
	if slices.ContainsFunc(lines[:len(lines)-1], func(line string) bool { return strings.TrimLeft(line, "\t") == strings.Trim(word, `'"\`) }) {
		return true
	}
	return !strings.ContainsAny(word, `'"\`) && strings.Contains(text, "\\\n")
}

// misreadSubstitution reports whether Bash 3.2 may end n, a $(...), before the parser does. It pairs parentheses and
// quotes without knowing heredocs, case patterns, comments or expansions, so none that could mislead it may be inside.
func misreadSubstitution(script string, n syntax.Node) (misread bool) {
	syntax.Walk(n, func(inner syntax.Node) bool {
		switch inner := inner.(type) {
		case *syntax.CaseClause:
			misread = true
		case *syntax.SglQuoted:
			misread = misread || strings.ContainsAny(inner.Value, "()")
		case *syntax.Lit:
			misread = misread || strings.ContainsAny(inner.Value, `()\`)
		case *syntax.ParamExp:
			misread = misread || !plainName.MatchString(source(script, inner))
		case *syntax.Redirect:
			if !isHeredoc(inner) {
				break
			}
			if inner.Hdoc == nil || inner.Hdoc.Pos().Offset() >= n.End().Offset() {
				misread = true
				break
			}
			open := 0
			for _, c := range source(script, inner.Hdoc) {
				switch c {
				case '(':
					open++
				case ')':
					open--
				}
				misread = misread || open < 0 || strings.ContainsRune("'\"`\\#", c)
			}
			misread = misread || open != 0
			return false
		}
		return !misread
	})
	return misread || oddInside.MatchString(source(script, n))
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
	case *syntax.CmdSubst:
		// Bash ends a backquoted command at the next backquote, quoted or not.
		return n.Backquotes && strings.ContainsAny(source(script, n), "'\"\\#<(") || misreadSubstitution(script, n)
	case *syntax.ProcSubst:
		return misreadSubstitution(script, n)
	case *syntax.ExtGlob:
		return !plainGlob.MatchString(source(script, n))
	case *syntax.Lit:
		return expansion.MatchString(n.Value)
	case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop:
		return names(n)
	case *syntax.Assign:
		return n.Index != nil
	case *syntax.ArrayElem:
		return n.Index != nil
	case *syntax.ParamExp:
		// Quotes mean something else in a double-quoted expansion.
		if strings.ContainsAny(source(script, n), `'"\`) {
			return true
		}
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

// allowedRedirect reports whether Edit and Read rules allow the file of a redirection, as they do for the file tools; one
// in the working directory is read without a rule.
// Its name must be plain text, and a relative one needs a script that never moves to another directory.
func allowedRedirect(rules []string, script string, r *syntax.Redirect, dirs Dirs, moves bool) bool {
	target := wordText(script, r.Word)
	if r.N != nil && strings.HasPrefix(r.N.Value, "{") || expands(r.Word) || strings.HasPrefix(target, "~") ||
		strings.HasPrefix(filepath.Clean(target), "/dev/") || !strings.HasPrefix(target, "/") && moves {
		return false
	}
	reads := r.Op == syntax.RdrIn || r.Op == syntax.RdrInOut
	return (!reads || InWorkingDir(target, dirs) || AllowedFile(rules, "Read", target, dirs)) && (r.Op == syntax.RdrIn || AllowedFile(rules, "Edit", target, dirs))
}

// movers are the builtins that change the working directory, run text or another builtin that may, or turn on
// aliases: all of Bash's but those known to do none of it.
var movers = []string{".", "alias", "bind", "builtin", "caller", "cd", "chdir", "command", "compgen", "complete", "compopt", "coproc",
	"dirs", "disown", "enable", "eval", "exec", "fc", "hash", "help", "history", "jobs", "logout", "mapfile", "popd", "pushd",
	"readarray", "set", "shopt", "source", "suspend", "trap", "unalias"}

var plainCommand = regexp.MustCompile(`^(?:[\w./+-]+|\[)$`)

// workingDirs returns the directories where the commands of a script may run, cwd first, or none when its text does not
// tell: only a plain cd outside loops and functions does, so the name of every command must be plain text and none of
// the other movers.
func workingDirs(script string, dirs Dirs) []string {
	places, known, loops := []string{dirs.Cwd}, !strings.Contains(script, "BASH_ALIASES"), uint(0)
	walkScript(script, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.FuncDecl:
			known = false
		case *syntax.WhileClause, *syntax.ForClause:
			loops = max(loops, n.End().Offset())
		case *syntax.CallExpr:
			if len(n.Args) == 0 {
				break
			}
			name := source(script, n.Args[0])
			if name != "cd" {
				known = known && plainCommand.MatchString(name) && !slices.Contains(movers, name)
				break
			}
			known = known && len(n.Args) == 2 && plainCommand.MatchString(source(script, n.Args[1])) && n.Pos().Offset() >= loops
			if !known {
				break
			}
			target := source(script, n.Args[1])
			known = !strings.HasPrefix(target, "-") && !strings.Contains(target, "..")
			for _, dir := range places {
				if dir = absolute(target, dir); !slices.ContainsFunc(places, func(place string) bool { return realPath(place) == realPath(dir) }) {
					places = append(places, dir)
				}
			}
		}
		return known && len(places) < maxPlaces
	})
	if !known || len(places) >= maxPlaces {
		return nil
	}
	return places
}

// maxPlaces bounds the directories of a script, which each cd may double.
const maxPlaces = 16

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

// RuleProblem says why no call can match a rule, empty when one can.
func RuleProblem(rule string) string {
	name, specifier, ok := splitRule(rule)
	kind := fileKinds[name]
	switch {
	case !ok || strings.ContainsAny(name, " \t"):
		return "a rule is written Tool or Tool(what)"
	case specifier == "" || name == "Bash" || name == kind || specifier == "*" && !strings.HasPrefix(name, "mcp__"):
		return ""
	case kind != "":
		return "a path for " + name + " goes in " + kind + "(...)"
	case name != "WebFetch":
		return "only Bash, Read, Edit and WebFetch take something in parentheses"
	case !strings.HasPrefix(specifier, "domain:"):
		return "WebFetch takes domain:<host>"
	}
	return ""
}
