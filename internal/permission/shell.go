package permission

import "strings"

type scanner struct {
	src      []rune
	at       int
	heredocs []heredoc
	commands [][]string
}

type heredoc struct {
	delimiter     string
	tabs, literal bool
}

type listKind int

const (
	commandList listKind = iota
	// arithmetic is what follows ((, where < and # are operators; it is still read as commands, since bash
	// takes ((a); b) for nested subshells.
	arithmetic
	// arrayItems are the words of name=(...), which run nothing by themselves.
	arrayItems
)

// shellCommands returns the words, quotes removed, of each simple command a Bash script runs, those inside
// subshells, substitutions, functions and control flow included. Redirections, comments and heredoc text are
// left out.
func shellCommands(script string) [][]string {
	s := &scanner{src: []rune(script)}
	s.list(commandList, false)
	return s.commands
}

func (s *scanner) peek(n int) rune {
	if s.at+n < len(s.src) {
		return s.src[s.at+n]
	}
	return 0
}

// until returns the text up to end, which it steps over; escapes keeps an escaped end inside.
func (s *scanner) until(end rune, escapes bool) string {
	start := s.at
	for ; s.at < len(s.src) && s.src[s.at] != end; s.at++ {
		if escapes && s.src[s.at] == '\\' {
			s.at++
		}
	}
	stop := min(s.at, len(s.src))
	s.at = min(stop+1, len(s.src))
	return string(s.src[start:stop])
}

// list reads commands to the end of the script or, when nested, to the parenthesis that closes them.
func (s *scanner) list(kind listKind, nested bool) {
	var words []string
	var word strings.Builder
	inWord, redirected := false, false
	cases := 0
	endWord := func() {
		if inWord {
			if !redirected {
				words = append(words, word.String())
			}
			redirected = false
		}
		word.Reset()
		inWord = false
	}
	endCommand := func() {
		endWord()
		redirected = false
		if words = openKeywords(words, &cases); len(words) > 0 && kind != arrayItems {
			s.commands = append(s.commands, words)
		}
		words = nil
	}
	for s.at < len(s.src) {
		ch := s.src[s.at]
		s.at++
		switch {
		case ch == '\\' && s.peek(0) == '\n':
			s.at++
		case ch == '\\':
			inWord = true
			if s.at < len(s.src) {
				word.WriteRune(s.src[s.at])
				s.at++
			}
		case ch == '\'':
			inWord = true
			word.WriteString(s.until('\'', false))
		case ch == '$' && s.peek(0) == '\'':
			inWord = true
			s.at++
			word.WriteString(s.until('\'', true))
		case ch == '"':
			inWord = true
			word.WriteString(s.expand('"'))
		case ch == '`' || (ch == '$' || kind != arithmetic && (ch == '<' || ch == '>')) && s.peek(0) == '(':
			inWord = true
			word.WriteString(s.substitution(ch))
		case ch == '#' && !inWord && kind != arithmetic:
			for s.at < len(s.src) && s.src[s.at] != '\n' {
				s.at++
			}
		case ch == '<' && s.peek(0) == '<' && s.peek(1) != '<' && kind != arithmetic:
			endWord()
			s.at++
			s.heredoc()
		case (ch == '<' || ch == '>' || ch == '&' && s.peek(0) == '>') && kind != arithmetic:
			// Digits right before the operator are the descriptor it redirects.
			if strings.Trim(word.String(), "0123456789") == "" {
				word.Reset()
				inWord = false
			}
			endWord()
			for strings.ContainsRune("<>&|", s.peek(0)) {
				s.at++
			}
			redirected = true
		case ch == '\n':
			endCommand()
			s.heredocBodies()
		case ch == ';' || ch == '&' || ch == '|':
			endCommand()
		case ch == '(' && inWord && strings.HasSuffix(word.String(), "="):
			s.list(arrayItems, true)
		case ch == '(' && s.peek(0) == ')':
			// name() declares a function.
			s.at++
			words = nil
			word.Reset()
			inWord = false
		case ch == '(':
			endCommand()
			s.parens(kind)
		case ch == ')':
			endWord()
			// Inside a case, an unopened parenthesis ends a pattern.
			if words = openKeywords(words, &cases); cases > 0 {
				words = nil
				continue
			}
			endCommand()
			if nested {
				return
			}
		case ch == ' ' || ch == '\t':
			endWord()
		default:
			inWord = true
			word.WriteRune(ch)
		}
	}
	endCommand()
}

// openKeywords drops the shell keywords that lead words, returning the command after them, and counts in
// cases the case statements still open.
func openKeywords(words []string, cases *int) []string {
	for len(words) > 0 {
		switch words[0] {
		case "{", "if", "then", "elif", "else", "while", "until", "do", "!", "coproc":
			words = words[1:]
		case "function":
			words = words[min(2, len(words)):]
		case "case":
			*cases++
			return nil
		case "esac":
			*cases = max(*cases-1, 0)
			return nil
		case "for", "select", "}", "fi", "done":
			return nil
		default:
			return words
		}
	}
	return nil
}

// parens reads the commands after an opening parenthesis.
func (s *scanner) parens(kind listKind) {
	if s.peek(0) == '(' {
		kind = arithmetic
	}
	s.list(kind, true)
}

// substitution reads the commands of the substitution opened by the rune just read and returns its source.
func (s *scanner) substitution(opener rune) string {
	start := s.at - 1
	if opener == '`' {
		script := strings.NewReplacer("\\`", "`", "\\\\", "\\", "\\$", "$").Replace(s.until('`', true))
		s.commands = append(s.commands, shellCommands(script)...)
	} else {
		s.at++
		s.parens(commandList)
	}
	return string(s.src[start:s.at])
}

// expand returns the text up to end, or all of it when end is 0, reading the substitutions the shell runs in it.
func (s *scanner) expand(end rune) string {
	var text strings.Builder
	for s.at < len(s.src) {
		ch := s.src[s.at]
		s.at++
		switch {
		case ch == end:
			return text.String()
		case ch == '\\' && s.peek(0) == '\n':
			s.at++
		case ch == '\\' && s.peek(0) != 0 && strings.ContainsRune("\"\\$`", s.peek(0)):
			text.WriteRune(s.src[s.at])
			s.at++
		case ch == '`' || ch == '$' && s.peek(0) == '(':
			text.WriteString(s.substitution(ch))
		default:
			text.WriteRune(ch)
		}
	}
	return text.String()
}

// heredoc reads the delimiter after <<.
func (s *scanner) heredoc() {
	var h heredoc
	if h.tabs = s.peek(0) == '-'; h.tabs {
		s.at++
	}
	for s.peek(0) == ' ' || s.peek(0) == '\t' {
		s.at++
	}
	var delimiter strings.Builder
	for ; s.at < len(s.src) && !strings.ContainsRune(" \t\n;&|<>()", s.src[s.at]); s.at++ {
		if ch := s.src[s.at]; strings.ContainsRune("'\"\\", ch) {
			h.literal = true
		} else {
			delimiter.WriteRune(ch)
		}
	}
	h.delimiter = delimiter.String()
	s.heredocs = append(s.heredocs, h)
}

// heredocBodies steps over the bodies that start at this line, reading the substitutions of the unquoted ones.
func (s *scanner) heredocBodies() {
	for _, h := range s.heredocs {
		var body strings.Builder
		for s.at < len(s.src) {
			line := s.until('\n', false)
			if h.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == h.delimiter {
				break
			}
			body.WriteString(line + "\n")
		}
		if !h.literal {
			text := &scanner{src: []rune(body.String())}
			text.expand(0)
			s.commands = append(s.commands, text.commands...)
		}
	}
	s.heredocs = nil
}
