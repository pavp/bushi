// Package content holds Bushi's runtime-neutral working instructions; adapters add each runtime's format.
package content

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"strings"
	"text/template"
)

//go:embed templates/*.tmpl
var templates embed.FS

type Thresholds struct {
	InvestigationCalls     int
	InvestigationTokensK   int
	SequentialLookups      int
	ExplorerHandoffTokensK int
	ExplorerMaxTurns       int
	InlineWriteFloorLines  int
	// ReviewTextLines is how many changed lines of text an agent follows go without the review trigger.
	ReviewTextLines        int
	SliceBudget            int
	ContextBackstopTokensK int
	TaskDocTokensK         int
	TaskLogEntries         int
	TaskNotesLines         int
}

// DefaultThresholds are heuristics still to calibrate against behavioral scenarios; templates render the resolved thresholds, never hardcode them.
var DefaultThresholds = Thresholds{
	InvestigationCalls:     3,
	InvestigationTokensK:   10,
	SequentialLookups:      5,
	ExplorerHandoffTokensK: 2,
	ExplorerMaxTurns:       150,
	InlineWriteFloorLines:  100,
	ReviewTextLines:        10,
	SliceBudget:            400,
	ContextBackstopTokensK: 150,
	TaskDocTokensK:         6,
	TaskLogEntries:         30,
	TaskNotesLines:         60,
}

type sectionNames struct {
	SkillsToLoad  string
	EditSurfaces  string
	Verification  string
	KnownFailures string
	UIReference   string
}

// Sections names the per-launch sections of a delegation prompt; parent instructions and agent contracts render the same names.
var Sections = sectionNames{
	SkillsToLoad:  "Skills to load",
	EditSurfaces:  "Edit surfaces",
	Verification:  "Verification",
	KnownFailures: "Known failures",
	UIReference:   "UI reference",
}

type TaskField struct {
	Key, Value string
}

// OptionalTaskKeys may be absent: documents written before them stay valid.
var OptionalTaskKeys = map[string]bool{"publish": true, "substacks": true}

// SubstackSlices is the slice count above which a plan must answer substacks.
const SubstackSlices = 5

// TaskFrontmatter is the one grammar of a task document's frontmatter; the scaffold, the validator and the skills share it.
var TaskFrontmatter = []TaskField{
	{"task", "<name, as in the file name>"},
	{"branch", "<feature branch>"},
	{"base", "<branch the feature branch starts from>"},
	{"base-commit", "<sha of base when the branch was created>"},
	{"test", "<command that runs the test suite>"},
	{"created", "<YYYY-MM-DD>"},
	{"budget", "<changed lines per slice, or exception>"},
	{"budget-source", "<default or user>"},
	{"forecast", "<low-high changed lines>"},
	{"delivery", "<stacked or chain; empty until the user approves the slice plan and picks its strategy>"},
	{"publish", "<empty, meaning substack when substacks lists cuts and end otherwise; end, every PR offered when the last slice passes; substack, each substack's PRs offered when its last slice passes; slice, each PR opens as its slice passes, only from the user's own words quoted in ## Log>"},
	{"substacks", fmt.Sprintf("<empty until answered; none, or the slices each substack ends after, ascending, as 2,4; answered once the plan has more than %d slices>", SubstackSlices)},
	{"slices", "<empty until slicing; then one line per slice: \"- <number> <name> <tasks, comma-separated> <start sha>\", without the start sha until the slice starts, then the slice's forecast as <low>-<high> (before or after the start sha), then budget=<n> or budget=exception only for a slice the user lets exceed budget>"},
}

const StyleDescription = "Bushi working instructions"

// OutputStyle returns the body of the single Bushi output style, without runtime frontmatter.
func OutputStyle(th Thresholds, f Features) (string, error) {
	return renderFS(templates, "style.md.tmpl", th, f)
}

// TaskDocumentRules returns the rules for keeping a task document, which hooks send once one exists.
func TaskDocumentRules() (string, error) {
	return renderFS(templates, "taskdoc-rules.md.tmpl", DefaultThresholds, Features{})
}

type templateData struct {
	Thresholds Thresholds
	Sections   sectionNames
	HighRisk   []RiskItem
	RiskLabels []string
	DocsLookup bool
	// Memory is the Engram capability; MemorySection is the instructions' Memory section, which needs it.
	Memory        bool
	MemorySection bool
	// SubstackSlices is the slice count that makes a plan answer substacks.
	SubstackSlices int
	ImageWidths    imageWidths
	Vocab          Vocabulary
}

// imageWidths are the display widths of a published evidence image by its place, kept apart from
// Thresholds so they never become user-configurable.
type imageWidths struct{ Pair, Triple, Single int }

var ImageWidths = imageWidths{Pair: 400, Triple: 260, Single: 760}

// newTemplateData holds the fields every renderer fills, so none can omit one a template reads.
func newTemplateData(th Thresholds, v Vocabulary) templateData {
	return templateData{Thresholds: th, Sections: Sections, SubstackSlices: SubstackSlices, ImageWidths: ImageWidths, Vocab: v.resolved()}
}

func renderFS(fsys fs.FS, name string, th Thresholds, f Features) (string, error) {
	t, err := template.New("").Option("missingkey=error").ParseFS(fsys, "templates/*.tmpl")
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	data := newTemplateData(th, f.Vocabulary)
	data.HighRisk, data.RiskLabels, data.DocsLookup, data.Memory = HighRiskItems, RiskLabels, !f.NoDocsLookup, !f.NoMemory
	data.MemorySection = data.Memory && !f.NoMemorySection
	if err := t.ExecuteTemplate(&b, name, data); err != nil {
		return "", err
	}
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}
