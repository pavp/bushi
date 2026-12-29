package capture

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseBlockReadsAStackedPair(t *testing.T) {
	got, err := ParseBlock(block("### T", "", "**Before**", "", "![Before: x](./a-before.png)", "", "**After**", "", "![After: x](./a-after.png)", "", "Input: same"))
	if err != nil {
		t.Fatal(err)
	}
	want := EvidenceCard{Title: "T", Layout: LayoutStacked, Panels: []Panel{
		{Label: "Before", Alt: "Before: x", Path: "a-before.png"},
		{Label: "After", Alt: "After: x", Path: "a-after.png"},
	}, Caption: "Input: same"}
	if !reflect.DeepEqual(got.Cards, []EvidenceCard{want}) {
		t.Fatalf("got %+v", got.Cards)
	}
}

func TestABeforeLabelMaySayWhereItWasObserved(t *testing.T) {
	got, err := ParseBlock(block(
		"### Stacked", "", "**Before (main branch)**", "", "![b](./b.png)", "", "**After**", "", "![a](./a.png)",
		"", "### Row", "", "| Before (main branch) | After |", "|---|---|", "| ![b](./b.png) | ![a](./a.png) |",
		"", "### Three", "", "| Reference | Before (release 1.2) | After |", "|---|---|---|", "| ![r](./r.png) | ![b](./b.png) | ![a](./a.png) |"))
	if err != nil {
		t.Fatal(err)
	}
	before := func(where string) Panel { return Panel{Label: "Before (" + where + ")", Alt: "b", Path: "b.png"} }
	after := Panel{Label: "After", Alt: "a", Path: "a.png"}
	want := []EvidenceCard{
		{Title: "Stacked", Layout: LayoutStacked, Panels: []Panel{before("main branch"), after}},
		{Title: "Row", Layout: LayoutRow, Panels: []Panel{before("main branch"), after}},
		{Title: "Three", Layout: LayoutRow, Panels: []Panel{{Label: "Reference", Alt: "r", Path: "r.png"}, before("release 1.2"), after}},
	}
	if !reflect.DeepEqual(got.Cards, want) {
		t.Fatalf("got %+v", got.Cards)
	}
}

func TestParseBlockReadsReferenceTablesAndNotRunCells(t *testing.T) {
	got, err := ParseBlock(block(
		"### Three", "", "| Reference | Before | After |", "|---|---|---|", "| ![r](./r.png) | not run on main | ![a](./a.png) |",
		"", "### New screen", "", "| Reference | After |", "|---|---|", "| ![r](./r2.png) | ![a](./a2.png) |"))
	if err != nil {
		t.Fatal(err)
	}
	want := []EvidenceCard{
		{Title: "Three", Layout: LayoutRow, Panels: []Panel{
			{Label: "Reference", Alt: "r", Path: "r.png"}, {Label: "Before", NotRun: "not run on main"}, {Label: "After", Alt: "a", Path: "a.png"}}},
		{Title: "New screen", Layout: LayoutRow, Panels: []Panel{
			{Label: "Reference", Alt: "r", Path: "r2.png"}, {Label: "After", Alt: "a", Path: "a2.png"}}},
	}
	if !reflect.DeepEqual(got.Cards, want) {
		t.Fatalf("got %+v", got.Cards)
	}
}

func TestParseBlockReadsColumnsThatNameTheirOwnSides(t *testing.T) {
	for _, labels := range [][]string{{"viewer", "admin"}, {"Flag off", "Flag on"}, {"English", "Español", "Deutsch"}} {
		var row []string
		var want []Panel
		for _, l := range labels {
			row = append(row, "![x](./x.png)")
			want = append(want, Panel{Label: l, Alt: "x", Path: "x.png"})
		}
		got, err := ParseBlock(block("### T", "", "| "+strings.Join(labels, " | ")+" |", strings.Repeat("|---", len(labels))+"|", "| "+strings.Join(row, " | ")+" |"))
		if err != nil {
			t.Errorf("%q: %v", labels, err)
			continue
		}
		if !reflect.DeepEqual(got.Cards, []EvidenceCard{{Title: "T", Layout: LayoutRow, Panels: want}}) {
			t.Errorf("%q: got %+v", labels, got.Cards)
		}
	}
}

func TestParseBlockReadsAVideoCard(t *testing.T) {
	got, err := ParseBlock(block("### Drag keeps order", "", "./drag.mp4", "", "Input: 14 s; watch the third card"))
	if err != nil {
		t.Fatal(err)
	}
	want := EvidenceCard{Title: "Drag keeps order", Layout: LayoutVideo, Panels: []Panel{{Path: "drag.mp4"}}, Caption: "Input: 14 s; watch the third card"}
	if !reflect.DeepEqual(got.Cards, []EvidenceCard{want}) {
		t.Fatalf("got %+v", got.Cards)
	}
}

func TestParseBlockRefusesOtherShapesNamingTheLine(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		line string
	}{
		"columns out of order": {block("### T", "", "| After | Before |", "|---|---|", "| ![a](./a.png) | ![b](./b.png) |"), "line 4:"},
		"reference alone":      {block("### T", "", "| Reference | Reference |", "|---|---|", "| ![a](./a.png) | ![b](./b.png) |"), "line 4:"},
		"stacked after first":  {block("### T", "", "**After**", "", "![a](./a.png)", "", "**Before**", "", "![b](./b.png)"), "line 4:"},
		"stacked half":         {block("### T", "", "**Before**", "", "![a](./a.png)"), "line 4:"},
		"before nowhere":       {block("### T", "", "**Before ()**", "", "![b](./b.png)", "", "**After**", "", "![a](./a.png)"), "line 4:"},
		"after with a place":   {block("### T", "", "| Before | After (main branch) |", "|---|---|", "| ![b](./b.png) | ![a](./a.png) |"), "line 4:"},
		"after and a role":     {block("### T", "", "| After | admin |", "|---|---|", "| ![a](./a.png) | ![b](./b.png) |"), "line 4:"},
		"lowercase sides":      {block("### T", "", "| before | after |", "|---|---|", "| ![b](./b.png) | ![a](./a.png) |"), "line 4:"},
		"sides in bold":        {block("### T", "", "| **Before** | **After** |", "|---|---|", "| ![b](./b.png) | ![a](./a.png) |"), "line 4:"},
		"sides in italics":     {block("### T", "", "| _Before_ | _After_ |", "|---|---|", "| ![b](./b.png) | ![a](./a.png) |"), "line 4:"},
		"one role twice":       {block("### T", "", "| admin | admin |", "|---|---|", "| ![a](./a.png) | ![b](./b.png) |"), "line 4:"},
		"a column unnamed":     {block("### T", "", "| admin | |", "|---|---|", "| ![a](./a.png) | ![b](./b.png) |"), "line 4:"},
		"images as header":     {block("### T", "", "| ![a](./a.png) | ![b](./b.png) |", "|---|---|", "| ![a](./a.png) | ![b](./b.png) |"), "line 4:"},
		"two images":           {block("### T", "", "![a](./a.png)", "![b](./b.png)"), "line 5:"},
		"not run alone":        {block("### T", "", "| Before | After |", "|---|---|", "| not run on main | not run on main |"), "line 6:"},
		"video with image":     {block("### T", "", "./v.mp4", "![a](./a.png)"), "line 5:"},
		"image off the folder": {block("### T", "", "![a](./../a.png)"), "line 4:"},
		"image in a subfolder": {block("### T", "", "![a](./x/a.png)"), "line 4:"},
		"video off the folder": {block("### T", "", "./../v.mp4"), "line 4:"},
	} {
		_, err := ParseBlock(tc.src)
		if err == nil || !strings.HasPrefix(err.Error(), tc.line) {
			t.Errorf("%s: got %v, want an error starting %q", name, err, tc.line)
		}
	}
}

func TestCheckBlockFilesNeedsEachImageAsAPNGInTheFolder(t *testing.T) {
	dir := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...)
	for name, data := range map[string][]byte{"a.png": png, "b.png": png, "fake.png": []byte("GIF89a not a png")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	card := func(paths ...string) Block {
		c := EvidenceCard{Title: "T", Layout: LayoutRow}
		for _, p := range paths {
			c.Panels = append(c.Panels, Panel{Path: p})
		}
		return Block{Cards: []EvidenceCard{c, {Title: "V", Layout: LayoutVideo, Panels: []Panel{{Path: "absent.mp4"}}}}}
	}
	if err := CheckBlockFiles(card("a.png", "b.png"), dir); err != nil {
		t.Fatalf("good block: %v", err)
	}
	for _, tc := range []struct{ path, want string }{
		{"fake.png", "fake.png is not a PNG"},
		{"missing.png", "missing.png: no such image"},
	} {
		err := CheckBlockFiles(card("a.png", tc.path), dir)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.path, err, tc.want)
		}
	}
}
