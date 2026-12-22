package permission

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// shellCommands returns the words, quotes removed, of each simple command a Bash script runs, those inside
// subshells, substitutions, functions and control flow included. Bash runs the lines before a syntax error, and
// a few scripts the parser refuses, so what it could not read is returned in unread.
func shellCommands(script string) (commands [][]string, unread string) {
	read := 0
	defer func() {
		if recover() != nil {
			unread = script[read:]
		}
	}()
	visit := func(n syntax.Node) bool {
		var words []string
		switch n := n.(type) {
		case *syntax.CallExpr:
			for _, a := range n.Assigns {
				words = append(words, source(script, a))
			}
			for _, w := range n.Args {
				words = append(words, wordText(script, w))
			}
		case *syntax.DeclClause, *syntax.TimeClause:
			words = strings.Fields(source(script, n))
		}
		if len(words) > 0 {
			commands = append(commands, words)
		}
		return true
	}
	err := syntax.NewParser().Stmts(strings.NewReader(script), func(s *syntax.Stmt) bool {
		syntax.Walk(s, visit)
		read = min(int(s.End().Offset()), len(script))
		return true
	})
	if err != nil {
		unread = script[read:]
	}
	return commands, unread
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
