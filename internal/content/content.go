// Package content holds Bushi's runtime-neutral working instructions; adapters add each runtime's format.
package content

import (
	"bytes"
	"embed"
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
	InlineWriteFloorLines  int
	SliceBudget            int
	ContextBackstopTokensK int
}

// DefaultThresholds are heuristics still to calibrate against behavioral scenarios; templates render them, never hardcode them.
var DefaultThresholds = Thresholds{
	InvestigationCalls:     3,
	InvestigationTokensK:   10,
	SequentialLookups:      5,
	ExplorerHandoffTokensK: 2,
	InlineWriteFloorLines:  100,
	SliceBudget:            400,
	ContextBackstopTokensK: 150,
}

type sectionNames struct {
	SkillsToLoad  string
	EditSurfaces  string
	Verification  string
	KnownFailures string
}

// Sections names the per-launch sections of a delegation prompt; parent instructions and agent contracts render the same names.
var Sections = sectionNames{
	SkillsToLoad:  "Skills to load",
	EditSurfaces:  "Edit surfaces",
	Verification:  "Verification",
	KnownFailures: "Known failures",
}

const StyleDescription = "Bushi working instructions"

// OutputStyle returns the body of the single Bushi output style, without runtime frontmatter.
func OutputStyle() (string, error) {
	return renderFS(templates, "style.md.tmpl")
}

type templateData struct {
	Thresholds Thresholds
	Sections   sectionNames
}

func renderFS(fsys fs.FS, name string) (string, error) {
	t, err := template.New("").Option("missingkey=error").ParseFS(fsys, "templates/*.tmpl")
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, name, templateData{DefaultThresholds, Sections}); err != nil {
		return "", err
	}
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}
