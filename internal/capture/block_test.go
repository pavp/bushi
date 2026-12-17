package capture

import (
	"reflect"
	"strings"
	"testing"
)

func block(lines ...string) string {
	return "<!-- evidence:start -->\n" + strings.Join(lines, "\n") + "\n<!-- evidence:end -->\n"
}

func TestParseBlockReadsCardsInOrder(t *testing.T) {
	src := block(
		"### Terminal images draw the pass mark",
		"",
		"```text",
		"go test ./...",
		"  | kept as is",
		"```",
		"",
		"| Before | After |",
		"|---|---|",
		"| ![Before: a \\| b, 2 lines](./marks-before.png) | ![After: [x] done](./marks-after.png) |",
		"",
		"Input: the same saved run of the suite.",
		"",
		"### A session attaches one filtered run",
		"",
		"![Terminal output of npm run e2e, 7 lines](./e2e-run-after.png)",
		"",
		"Count: tried once.",
		"",
		"### No caption here",
		"",
		"![Plan only](./plan-after.png)",
	)
	got, err := ParseBlock(src)
	if err != nil {
		t.Fatalf("ParseBlock: %v", err)
	}
	want := Block{Cards: []EvidenceCard{
		{
			Title:  "Terminal images draw the pass mark",
			Code:   "go test ./...\n  | kept as is",
			Layout: LayoutRow,
			Panels: []Panel{
				{Label: "Before", Alt: "Before: a | b, 2 lines", Path: "marks-before.png"},
				{Label: "After", Alt: "After: [x] done", Path: "marks-after.png"},
			},
			Caption: "Input: the same saved run of the suite.",
		},
		{
			Title:   "A session attaches one filtered run",
			Layout:  LayoutSingle,
			Panels:  []Panel{{Alt: "Terminal output of npm run e2e, 7 lines", Path: "e2e-run-after.png"}},
			Caption: "Count: tried once.",
		},
		{
			Title:  "No caption here",
			Layout: LayoutSingle,
			Panels: []Panel{{Alt: "Plan only", Path: "plan-after.png"}},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseBlock:\n got %+v\nwant %+v", got, want)
	}
}

func TestParseBlockReadsEachCaptionKind(t *testing.T) {
	for _, caption := range []string{"Input: a", "Conditions: b", "Count: c", "Identical output: 3 of 3 commands compared"} {
		got, err := ParseBlock(block("### T", "", "![x](./a.png)", "", caption))
		if err != nil {
			t.Fatalf("%q: %v", caption, err)
		}
		if got.Cards[0].Caption != caption {
			t.Fatalf("caption %q, want %q", got.Cards[0].Caption, caption)
		}
	}
}

func TestParseBlockReadsABlockWithoutCards(t *testing.T) {
	for _, note := range []string{
		"No images or video for this change.",
		"Evidence in #482.",
		"Evidence in a later pull request that builds on this one, not open yet.",
	} {
		got, err := ParseBlock(block(note))
		if err != nil {
			t.Fatalf("%q: %v", note, err)
		}
		if !reflect.DeepEqual(got, Block{Note: note}) {
			t.Fatalf("%q: got %+v", note, got)
		}
	}
}

func TestParseBlockRefusesTextOutsideTheGrammar(t *testing.T) {
	for name, src := range map[string]string{
		"no markers":         "### T\n\n![x](./a.png)\n",
		"prose line":         block("### T", "", "![x](./a.png)", "", "Proven: it works."),
		"two captions":       block("### T", "", "![x](./a.png)", "", "Count: 1", "Count: 2"),
		"card without media": block("### T", "", "Input: a"),
		"text before cards":  block("Summary", "", "### T", "", "![x](./a.png)"),
		"unclosed code":      block("### T", "", "```", "x", "![x](./a.png)"),
	} {
		if _, err := ParseBlock(src); err == nil {
			t.Errorf("%s: ParseBlock accepted it", name)
		}
	}
}
