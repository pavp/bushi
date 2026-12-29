package capture

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Block is an evidence block: its cards in order, or the one note line a block without cards holds.
type Block struct {
	Cards []EvidenceCard
	Note  string
}

// Layout says how a card's panels sit.
type Layout int

const (
	LayoutSingle Layout = iota
	LayoutRow
	LayoutStacked
	LayoutVideo
)

// EvidenceCard is one criterion of an evidence block: its title, the text input shown above its media, its panels
// and at most one caption line.
type EvidenceCard struct {
	Title   string
	Code    string
	Layout  Layout
	Panels  []Panel
	Caption string
}

// Panel is one image of a card; Label is its column or heading (Before, After, Reference or a role), empty when alone.
// A side the block could not capture holds only NotRun, its cell text.
type Panel struct {
	Label  string
	Alt    string
	Path   string
	NotRun string
}

const (
	blockStart = "<!-- evidence:start -->"
	blockEnd   = "<!-- evidence:end -->"
)

var (
	captionPrefixes = []string{"Input: ", "Conditions: ", "Count: ", "Identical output: "}
	tableHeaders    = map[string]bool{"Before|After": true, "Reference|Before|After": true, "Reference|After": true}
	videoLine       = regexp.MustCompile(`^\./(\S+\.mp4)$`)
	evidenceIn      = regexp.MustCompile(`^Evidence in #[1-9]\d*\.$`)
	// beforeLabel is Before, or Before with where it was observed when that was not the target branch.
	beforeLabel = regexp.MustCompile(`^Before( \([^()|*]+\))?$`)
	// sideLabel starts as a side of a pair does, so a header with one is a pair's, and wrong in any other form.
	sideLabel = regexp.MustCompile(`(?i)^(before|after|reference)\b`)
	// labelMarks are the Markdown marks a label may be set in.
	labelMarks = "*_`"
	tableRule  = regexp.MustCompile(`^:?-{3,}:?$`)
	// ImageRef matches the end of an image written `![<alt>](./<file>.png)`; its alt is found by ImageAlt.
	ImageRef    = regexp.MustCompile(`\]\(\./([^)\s]+\.png)\)`)
	wholeImage  = regexp.MustCompile(ImageRef.String() + "$")
	markdownEsc = regexp.MustCompile(`\\([[:punct:]])`)
	noteLines   = map[string]bool{"No images or video for this change.": true, "Evidence in a later pull request that builds on this one, not open yet.": true}
)

// ImageAlt returns the alt text that ends at s[end], a "]", back to the "![" that opens it; it walks back since an
// alt bushi capture prints may hold balanced brackets, which Markdown allows.
func ImageAlt(s string, end int) (string, bool) {
	depth := 0
	for i := end - 1; i >= 0; i-- {
		if escaped(s, i) {
			continue
		}
		switch s[i] {
		case ']':
			depth++
		case '[':
			if depth > 0 {
				depth--
				continue
			}
			if i > 0 && s[i-1] == '!' && !escaped(s, i-1) {
				return s[i+1 : end], true
			}
			return "", false
		}
	}
	return "", false
}

func escaped(s string, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}

// UnescapeMarkdown drops the backslash before each escaped punctuation character.
func UnescapeMarkdown(s string) string {
	return markdownEsc.ReplaceAllString(s, "$1")
}

// blockImage reads s when all of it is one image written `![<alt>](./<file>.png)`.
func blockImage(s string) (alt, path string, ok bool) {
	at := wholeImage.FindStringSubmatchIndex(s)
	if at == nil {
		return "", "", false
	}
	raw, found := ImageAlt(s, at[0])
	if !found || len("![")+len(raw) != at[0] {
		return "", "", false
	}
	return UnescapeMarkdown(raw), s[at[2]:at[3]], true
}

// ParseBlock reads the evidence block in src, refusing any line outside its grammar.
func ParseBlock(src string) (Block, error) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	start, end := -1, -1
	for i, l := range lines {
		switch strings.TrimSpace(l) {
		case blockStart:
			if start >= 0 {
				return Block{}, fmt.Errorf("line %d: a second %s", i+1, blockStart)
			}
			start = i
		case blockEnd:
			if end >= 0 {
				return Block{}, fmt.Errorf("line %d: a second %s", i+1, blockEnd)
			}
			end = i
		}
	}
	if start < 0 || end < start {
		return Block{}, fmt.Errorf("no block between %s and %s", blockStart, blockEnd)
	}
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	p := &parser{lines: lines, i: start + 1, end: end}
	return p.block()
}

type parser struct {
	lines  []string
	i, end int
}

func (p *parser) line() string { return p.lines[p.i] }

func (p *parser) skipBlank() {
	for p.i < p.end && strings.TrimSpace(p.line()) == "" {
		p.i++
	}
}

func (p *parser) fail(format string, args ...any) error {
	return fmt.Errorf("line %d: "+format, append([]any{p.i + 1}, args...)...)
}

func (p *parser) block() (Block, error) {
	var b Block
	p.skipBlank()
	if p.i == p.end {
		return b, p.fail("the block is empty")
	}
	if l := p.line(); !strings.HasPrefix(l, "### ") {
		if !noteLines[l] && !evidenceIn.MatchString(l) {
			return b, p.fail("expected a card title (### ) or a note line, got %q", l)
		}
		b.Note = l
		p.i++
		p.skipBlank()
		if p.i < p.end {
			return b, p.fail("nothing may follow %q", b.Note)
		}
		return b, nil
	}
	for p.i < p.end {
		c, err := p.card()
		if err != nil {
			return Block{}, err
		}
		b.Cards = append(b.Cards, c)
	}
	return b, nil
}

func (p *parser) card() (EvidenceCard, error) {
	c := EvidenceCard{Title: strings.TrimSpace(strings.TrimPrefix(p.line(), "### "))}
	if c.Title == "" {
		return c, p.fail("a card title is empty")
	}
	p.i++
	p.skipBlank()
	if p.i < p.end && strings.HasPrefix(p.line(), "```") {
		open := p.i
		var code []string
		for p.i++; p.i < p.end && p.line() != "```"; p.i++ {
			code = append(code, p.lines[p.i])
		}
		if p.i == p.end {
			p.i = open
			return c, p.fail("a code block is not closed")
		}
		c.Code = strings.Join(code, "\n")
		p.i++
		p.skipBlank()
	}
	if p.i == p.end {
		return c, p.fail("card %q has no image", c.Title)
	}
	if strings.HasPrefix(p.line(), "|") {
		if err := p.table(&c); err != nil {
			return c, err
		}
	} else if _, ok := p.boldBefore(); ok {
		if err := p.stacked(&c); err != nil {
			return c, err
		}
	} else if m := videoLine.FindStringSubmatch(p.line()); m != nil {
		if !inFolder(m[1]) {
			return c, p.fail("video %q is outside the evidence folder", m[1])
		}
		c.Layout, c.Panels = LayoutVideo, []Panel{{Path: m[1]}}
		p.i++
	} else if alt, path, ok := blockImage(p.line()); ok {
		if !inFolder(path) {
			return c, p.fail("image %q is outside the evidence folder", path)
		}
		c.Layout, c.Panels = LayoutSingle, []Panel{{Alt: alt, Path: path}}
		p.i++
	} else {
		return c, p.fail("card %q has no image: expected one, got %q", c.Title, p.line())
	}
	p.skipBlank()
	if p.i < p.end && !strings.HasPrefix(p.line(), "### ") {
		for _, prefix := range captionPrefixes {
			if strings.HasPrefix(p.line(), prefix) {
				c.Caption = p.line()
				p.i++
				p.skipBlank()
				break
			}
		}
	}
	if p.i < p.end && !strings.HasPrefix(p.line(), "### ") {
		return c, p.fail("unexpected line in card %q: %q", c.Title, p.line())
	}
	return c, nil
}

// table reads a header of column labels, its rule and one row of images.
func (p *parser) table(c *EvidenceCard) error {
	if p.i+2 >= p.end {
		return p.fail("a table needs a header, a rule and one row of images")
	}
	header, ok := cells(p.line())
	if !ok || len(header) < 2 {
		return p.fail("expected a table header of column labels, got %q", p.line())
	}
	columns := slices.Clone(header)
	for i, h := range columns {
		if beforeLabel.MatchString(h) {
			columns[i] = "Before"
		}
	}
	if !tableHeaders[strings.Join(columns, "|")] && !ownLabels(header) {
		return p.fail("columns %q: a table is | Before | After |, | Reference | Before | After |, | Reference | After | or names each column its own way, as | viewer | admin |", strings.Join(header, " | "))
	}
	p.i++
	rule, ok := cells(p.line())
	if !ok || len(rule) != len(header) {
		return p.fail("expected a table rule of %d columns, got %q", len(header), p.line())
	}
	for _, r := range rule {
		if !tableRule.MatchString(r) {
			return p.fail("expected a table rule, got %q", p.line())
		}
	}
	p.i++
	row, ok := cells(p.line())
	if !ok || len(row) != len(header) {
		return p.fail("expected a row of %d images, got %q", len(header), p.line())
	}
	c.Layout = LayoutRow
	images := 0
	for k, cell := range row {
		if strings.HasPrefix(cell, "not run on ") {
			c.Panels = append(c.Panels, Panel{Label: header[k], NotRun: cell})
			continue
		}
		alt, path, ok := blockImage(cell)
		if !ok {
			return p.fail("the %s cell is neither an image nor \"not run on <target>\": %q", header[k], cell)
		}
		if !inFolder(path) {
			return p.fail("image %q is outside the evidence folder", path)
		}
		images++
		c.Panels = append(c.Panels, Panel{Label: header[k], Alt: alt, Path: path})
	}
	if images == 0 {
		return p.fail("a table row needs at least one image")
	}
	p.i++
	return nil
}

// ownLabels reports whether header names results that are no before and after, such as two roles, each its own way.
func ownLabels(header []string) bool {
	for i, h := range header {
		if h == "" || strings.Contains(h, "![") || sideLabel.MatchString(strings.TrimLeft(h, labelMarks)) || slices.Contains(header[:i], h) {
			return false
		}
	}
	return true
}

// cells splits a table line on its unescaped pipes, trimming each cell; the escaped pipes stay for UnescapeMarkdown.
func cells(line string) ([]string, bool) {
	if len(line) < 2 || line[0] != '|' || line[len(line)-1] != '|' || escaped(line, len(line)-1) {
		return nil, false
	}
	var out []string
	from := 1
	for i := 1; i < len(line); i++ {
		if line[i] == '|' && !escaped(line, i) {
			out = append(out, strings.TrimSpace(line[from:i]))
			from = i + 1
		}
	}
	return out, true
}

// boldBefore returns the label of a **Before** heading, which may say where it was observed.
func (p *parser) boldBefore() (string, bool) {
	l := p.line()
	label := strings.TrimSuffix(strings.TrimPrefix(l, "**"), "**")
	return label, l == "**"+label+"**" && beforeLabel.MatchString(label)
}

// stacked reads a pair written as a **Before** heading and its image, then an **After** heading and its image.
func (p *parser) stacked(c *EvidenceCard) error {
	open := p.i
	c.Layout = LayoutStacked
	before, _ := p.boldBefore()
	for _, label := range []string{before, "After"} {
		p.skipBlank()
		if p.i == p.end || p.line() != "**"+label+"**" {
			p.i = open
			return p.fail("a stacked pair is **Before** and its image, then **After** and its image")
		}
		p.i++
		p.skipBlank()
		if p.i == p.end {
			p.i = open
			return p.fail("a stacked pair is **Before** and its image, then **After** and its image")
		}
		alt, path, ok := blockImage(p.line())
		if !ok {
			return p.fail("expected the %s image, got %q", label, p.line())
		}
		if !inFolder(path) {
			return p.fail("image %q is outside the evidence folder", path)
		}
		c.Panels = append(c.Panels, Panel{Label: label, Alt: alt, Path: path})
		p.i++
	}
	return nil
}

// inFolder reports whether name names a file directly in the evidence folder.
func inFolder(name string) bool {
	return name != "" && !strings.ContainsAny(name, "/\\")
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// CheckBlockFiles reports the first image of b that is missing from dir or is not a PNG; videos stay in the
// pull request body, so they are not read.
func CheckBlockFiles(b Block, dir string) error {
	for _, c := range b.Cards {
		if c.Layout == LayoutVideo {
			continue
		}
		for _, pn := range c.Panels {
			if pn.Path == "" {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, pn.Path))
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%s: no such image in %s", pn.Path, dir)
			}
			if err != nil {
				return err
			}
			if !bytes.HasPrefix(data, pngMagic) {
				return fmt.Errorf("%s is not a PNG", pn.Path)
			}
		}
	}
	return nil
}
