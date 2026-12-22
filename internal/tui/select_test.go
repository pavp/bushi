package tui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/ops"
)

// severalRecorded is the selector's design: a shell that names no config dir, its default without Bushi,
// and three recorded installs, one current, one by another version and one whose manifest is gone.
func severalRecorded(t *testing.T) (f *fakeOps, h string) {
	t.Helper()
	h, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	bushi, two, three, def := h+"/.claude-bushi", h+"/.claude2", h+"/.claude3", h+"/.claude"
	shell := ops.Status{ConfigDir: def, ShellDir: def, Version: "0.12.1", Recorded: []string{bushi, two, three},
		RecordPath: h + "/.bushi/installs.json", Candidates: []ops.Candidate{
			{Dir: bushi, Installed: true, Current: true, Recorded: true},
			{Dir: two, Installed: true, Recorded: true},
			{Dir: three, Recorded: true},
			{Dir: def, Shell: true},
		}}
	opened := shell
	opened.ConfigDir, opened.Installed, opened.Current = bushi, true, true
	byOther := shell
	byOther.ConfigDir, byOther.Installed = two, true
	return &fakeOps{status: shell, selectStatus: map[string]ops.Status{bushi: opened, two: byOther, def: shell}}, h
}

// flat is a view's words in order, without the panel's border, so wrapped text reads as one line.
func flat(view string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ", "╭", " ", "╮", " ", "╰", " ", "╯", " ", "─", " ").Replace(view)), " ")
}

func TestTheSelectorShowsEveryCandidateInTheDesignsOrder(t *testing.T) {
	f, _ := severalRecorded(t)
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view := plain(m)
	if len(f.selected) != 0 {
		t.Errorf("the selector selected %v before a choice", f.selected)
	}
	want := []string{
		"bushi 0.12.1",
		"Choose an install",
		"3 installs recorded in ~/.bushi/installs.json. This shell has CLAUDE_CONFIG_DIR unset (~/.claude).",
		"this bushi 0.12.1",
		"▸ ~/.claude-bushi ● installed, current",
		"~/.claude2 ● installed · written by an older bushi; upgrade or install refreshes it",
		"without Bushi",
		"~/.claude not installed · this shell · install here",
		"~/.claude3 ○ directory missing; doctor can prune it",
		"u upgrades this bushi and refreshes its installs. Installs of another bushi are never changed.",
		"↑/↓ move • enter open • u refresh installs • q quit",
	}
	words, at := flat(view), 0
	for _, w := range want {
		i := strings.Index(words[at:], w)
		if i < 0 {
			t.Fatalf("the selector lacks %q after the previous line:\n%s", w, view)
		}
		at += i + len(w)
	}
	if !strings.Contains(view, "▸ ~/.claude-bushi"+strings.Repeat(" ", 26-len("~/.claude-bushi"))+"● installed, current") {
		t.Errorf("the status does not follow the directory column:\n%s", view)
	}
	for _, gone := range []string{"Install", "Suggested", "Quit"} {
		for _, l := range strings.Split(view, "\n") {
			if strings.HasPrefix(strings.TrimLeft(l, " ▸"), gone) {
				t.Errorf("the selector shows the menu's %q:\n%s", gone, view)
			}
		}
	}
}

func TestTheSelectorColoursEachStateWithTheHomeStyles(t *testing.T) {
	f, _ := severalRecorded(t)
	// Wide enough for the older-bushi state's full text.
	sized, _ := New(f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m := sized.(Model)
	s, view := m.st, m.View().Content
	for _, want := range []string{
		s.ok.Background(s.p.selected).Render("● installed, current"),
		s.warn.Render("● installed · written by an older bushi; upgrade or install refreshes it"),
		s.dim.Render("○ directory missing; doctor can prune it"),
		s.dim.Render("not installed · this shell · install here"),
		s.accent.Background(s.p.selected).Render("▸ ") + s.accent.Bold(true).Background(s.p.selected).Render("~/.claude-bushi"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the selector lacks the styled %q", want)
		}
	}
}

// statusColumns is how far each row's state sits from the screen's left margin, the cursor's two cells included.
func statusColumns(view string, states ...string) []int {
	lines, margin := strings.Split(view, "\n"), 0
	for _, l := range lines {
		if strings.Contains(l, "Choose an install") {
			margin = len(l) - len(strings.TrimLeft(l, " "))
		}
	}
	var cols []int
	for _, l := range lines {
		for _, s := range states {
			if i := strings.Index(l, s); i >= 0 {
				cols = append(cols, lipgloss.Width(l[:i])-margin)
			}
		}
	}
	return cols
}

func TestTheDirectoryColumnIsTheArtboardsWidthOrTheLongestPath(t *testing.T) {
	states := []string{"● installed", "○ directory missing", "not installed"}
	f, h := severalRecorded(t)
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if got := statusColumns(plain(m), states...); !slices.Equal(got, []int{28, 28, 28, 28}) {
		t.Errorf("state columns %v, want the cursor and a 26-cell directory column:\n%s", got, plain(m))
	}
	long := h + "/.claude-a-directory-name-past-the-column"
	f, _ = severalRecorded(t)
	f.status.Candidates[1].Dir = long
	m, _ = New(f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	want := 2 + lipgloss.Width(home(long)) + 2
	if got := statusColumns(plain(m), states...); !slices.Equal(got, []int{want, want, want, want}) {
		t.Errorf("state columns %v, want %d, the longest path and two cells:\n%s", got, want, plain(m))
	}
}

func TestTheHighlightStartsOnTheFirstInstallWhoseDirectoryExists(t *testing.T) {
	f, h := severalRecorded(t)
	c := f.status.Candidates
	f.status.Candidates = []ops.Candidate{c[2], c[1], c[0], c[3]}
	if view := plain(New(f)); !strings.Contains(view, "▸ ~/.claude2") {
		t.Errorf("the highlight is not on %s/.claude2:\n%s", h, view)
	}
}

func TestEnterOpensTheHighlightedInstallInTheMenu(t *testing.T) {
	f, h := severalRecorded(t)
	m, _ := press(t, New(f), "down", "enter")
	if !slices.Equal(f.selected, []string{h + "/.claude2"}) {
		t.Fatalf("selected %v, want %s/.claude2", f.selected, h)
	}
	view := plain(m)
	for _, want := range []string{"~/.claude2  ● installed by another bushi version", "▸ Re-install: written by another bushi version", "Quit"} {
		if !strings.Contains(view, want) {
			t.Errorf("the menu after the choice lacks %q:\n%s", want, view)
		}
	}
}

func TestEnterOnTheShellsTargetOffersToInstallThere(t *testing.T) {
	f, h := severalRecorded(t)
	m, _ := press(t, New(f), "down", "down", "enter")
	if !slices.Equal(f.selected, []string{h + "/.claude"}) {
		t.Fatalf("selected %v, want %s/.claude", f.selected, h)
	}
	if view := plain(m); !strings.Contains(view, "~/.claude  ● not installed") || !strings.Contains(view, "▸ Install Bushi in ~/.claude") {
		t.Errorf("the menu after choosing the shell's target:\n%s", view)
	}
}

func TestOpeningAnInstallNamesItsRuntime(t *testing.T) {
	f, _ := severalRecorded(t)
	f.status.Candidates[1].Runtime = "pi"
	if press(t, New(f), "down", "enter"); f.selectedRuntime != "pi" {
		t.Errorf("the selector opened runtime %q, want the candidate's", f.selectedRuntime)
	}
	f = onlyRecorded()
	f.status.Candidates = []ops.Candidate{{Dir: "/u/.claude-bushi", Runtime: "pi", Recorded: true}, {Dir: "/u/.claude", Shell: true}}
	if New(f); f.selectedRuntime != "pi" {
		t.Errorf("the start opened runtime %q, want the candidate's", f.selectedRuntime)
	}
}

func TestEnterOnAMissingDirectoryStaysOnTheSelector(t *testing.T) {
	f, _ := severalRecorded(t)
	m, cmd := press(t, New(f), "down", "down", "down", "enter")
	if len(f.selected) != 0 || quits(cmd) || !strings.Contains(plain(m), "Choose an install") {
		t.Errorf("enter on a missing directory: selected %v, quits %v:\n%s", f.selected, quits(cmd), plain(m))
	}
}

func TestTheSelectorQuits(t *testing.T) {
	for _, k := range []string{"q", "esc", "ctrl+c"} {
		f, _ := severalRecorded(t)
		if _, cmd := press(t, New(f), k); !quits(cmd) || len(f.selected) != 0 {
			t.Errorf("%s: quits %v, selected %v", k, quits(cmd), f.selected)
		}
	}
}

func TestTheSelectorOnlyOpensForSeveralRecordedInstallsAndAnUnnamedEmptyShell(t *testing.T) {
	for name, change := range map[string]func(*fakeOps){
		"shell names a dir":   func(f *fakeOps) { f.status.ShellNamesDir = true },
		"shell dir installed": func(f *fakeOps) { f.status.Installed, f.status.Current = true, true },
		"one recorded":        func(f *fakeOps) { f.status.Recorded = f.status.Recorded[:1] },
		"none recorded":       func(f *fakeOps) { f.status.Recorded = nil },
	} {
		f, _ := severalRecorded(t)
		change(f)
		if view := plain(New(f)); strings.Contains(view, "Choose an install") || !strings.Contains(view, "Quit") {
			t.Errorf("%s: the selector opened:\n%s", name, view)
		}
	}
}

func TestTheSelectorKeepsItsFooterOnShortTerminals(t *testing.T) {
	for _, size := range [][2]int{{40, 15}, {60, 20}, {40, 8}} {
		w, h := size[0], size[1]
		f, _ := severalRecorded(t)
		m, _ := New(f).Update(tea.WindowSizeMsg{Width: w, Height: h})
		// Below 60 columns the u key wraps the footer onto a second line.
		last, lastSwitching := "↑/↓ move • enter open • u refresh installs • q quit", "↑/↓ move • enter open • u refresh installs • esc back"
		if w < 60 {
			last, lastSwitching = "u refresh installs • q quit", "u refresh installs • esc back"
		}
		fitsWithFooterLast(t, "startup", plain(m), w, h, last)
		m, _ = press(t, m, "down")
		if view := plain(m); !strings.Contains(view, "▸ ~/.claude2") {
			t.Errorf("%dx%d: the highlighted install is off screen:\n%s", w, h, view)
		}
		_, _, m = openedFromSeveral(t)
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m, _ = chooseItem(t, m, "Switch install")
		fitsWithFooterLast(t, "switching", plain(m), w, h, lastSwitching)
	}
}

func TestTheSelectorKeepsItsNoteWhenTheTerminalIsTallEnough(t *testing.T) {
	f, _ := severalRecorded(t)
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 60, Height: 40})
	if view := plain(m); !strings.Contains(flat(view), selectNote) || !strings.Contains(view, "\n   \n") {
		t.Errorf("a tall terminal loses the note or the blank lines:\n%s", view)
	}
}

func TestTheSelectorCountsOneRecordedInstallInTheSingular(t *testing.T) {
	f, h := severalRecorded(t)
	f.status.Candidates = []ops.Candidate{f.status.Candidates[0], f.status.Candidates[3]}
	m := New(f)
	m.screen = selectScreen
	if view := flat(plain(m)); !strings.Contains(view, "1 install recorded in ~/.bushi/installs.json.") {
		t.Errorf("one recorded install in %s:\n%s", h, view)
	}
}

func TestTheSelectorFitsNarrowTerminalsWithoutCJKOrEmoji(t *testing.T) {
	for _, width := range []int{40, 60} {
		f, _ := severalRecorded(t)
		m, _ := New(f).Update(tea.WindowSizeMsg{Width: width, Height: 30})
		view := plain(m)
		for _, l := range strings.Split(view, "\n") {
			if w := lipgloss.Width(l); w > width {
				t.Errorf("%d columns: a %d-column line: %q", width, w, l)
			}
		}
		for _, r := range view {
			if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0x1F000 {
				t.Errorf("%d columns: the selector shows %q (U+%04X)", width, r, r)
			}
		}
		if !strings.Contains(view, "Choose an install") || !strings.Contains(flat(view), "↑/↓ move • enter open") || !strings.Contains(flat(view), "u refresh installs • q quit") {
			t.Errorf("%d columns: the selector lost its title or keys:\n%s", width, view)
		}
	}
}
