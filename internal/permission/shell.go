package permission

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// shellCommands returns the words, quotes removed, of each simple command a Bash script runs, those inside
// subshells, substitutions, functions and control flow included. Bash runs the lines before a syntax error, and
// a few scripts the parser refuses, so what it could not read is returned in unread. redirects are the files it
// opens by redirection.
func shellCommands(script string) (commands [][]string, redirects []fileUse, unread string) {
	read, ok := walkScript(script, func(n syntax.Node) bool {
		if r, ok := n.(*syntax.Redirect); ok {
			switch r.Op {
			case syntax.RdrIn:
				redirects = append(redirects, fileUse{path: wordText(script, r.Word), after: len(commands)})
			case syntax.DplOut:
				// >& with a name, not a descriptor, writes a file.
				if name := wordText(script, r.Word); strings.Trim(name, "0123456789-") != "" {
					redirects = append(redirects, fileUse{path: name, write: true, after: len(commands)})
				}
			case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrInOut, syntax.RdrAll, syntax.AppAll:
				redirects = append(redirects, fileUse{path: wordText(script, r.Word), write: true, after: len(commands)})
			}
		}
		if words := commandWords(script, n); len(words) > 0 {
			commands = append(commands, words)
		}
		return true
	})
	if !ok {
		unread = script[read:]
	}
	return commands, redirects, unread
}

// walkScript visits every statement of a Bash script up to the first one the parser cannot read. read is where the
// last visited statement ends, and ok is false when something after it could not be read.
func walkScript(script string, visit func(syntax.Node) bool) (read int, ok bool) {
	// The parser panics on some scripts.
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	err := syntax.NewParser().Stmts(strings.NewReader(script), func(s *syntax.Stmt) bool {
		syntax.Walk(s, visit)
		read = min(int(s.End().Offset()), len(script))
		return true
	})
	return read, err == nil
}

// ruleWords returns the text of a rule as commandForms writes the command it describes. A rule that is more
// than one plain command keeps what the reading would drop, such as a redirection or a final &.
func ruleWords(specifier string) string {
	file, err := syntax.NewParser().Parse(strings.NewReader(specifier), "")
	if err == nil && len(file.Stmts) == 1 {
		s := file.Stmts[0]
		whole := s.Pos().Offset() == 0 && int(s.End().Offset()) == len(specifier) && !s.Background && !s.Semicolon.IsValid()
		if words := commandWords(specifier, s.Cmd); whole && len(s.Redirs) == 0 && !s.Negated && len(words) > 0 {
			return strings.Join(words, " ")
		}
	}
	return unquote(specifier)
}

// commandWords returns the words of n when it is a simple command, a declaration or a timed one.
func commandWords(script string, n syntax.Node) (words []string) {
	switch n := n.(type) {
	case *syntax.CallExpr:
		for _, a := range n.Assigns {
			words = append(words, source(script, a))
		}
		for _, w := range n.Args {
			words = append(words, wordText(script, w))
		}
	case *syntax.DeclClause:
		for _, a := range n.Assigns {
			words = append(words, source(script, a))
		}
		words = append(words, n.Variant.Value)
		for _, a := range n.Args {
			words = append(words, unquote(source(script, a)))
		}
	case *syntax.LetClause:
		words = []string{"let"}
		for _, e := range n.Exprs {
			words = append(words, unquote(source(script, e)))
		}
	case *syntax.TimeClause:
		words = []string{"time"}
		if n.PosixFormat {
			words = append(words, "-p")
		}
		if n.Stmt != nil && n.Stmt.Cmd != nil {
			words = append(words, commandWords(script, n.Stmt.Cmd)...)
		}
	}
	return words
}

func source(script string, n syntax.Node) string {
	return script[n.Pos().Offset():n.End().Offset()]
}

var doubleQuoted = strings.NewReplacer("\\\n", "", `\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`")

// wordText returns w without its quotes; expansions stay as written.
func wordText(script string, w *syntax.Word) string {
	var text strings.Builder
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			text.WriteString(unquote(part.Value))
		case *syntax.SglQuoted:
			text.WriteString(part.Value)
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok {
					text.WriteString(doubleQuoted.Replace(lit.Value))
				} else {
					text.WriteString(source(script, inner))
				}
			}
		default:
			text.WriteString(source(script, part))
		}
	}
	return text.String()
}
