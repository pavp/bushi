package taskdoc

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// AnalysisDir holds analysis documents; unlike task documents they need no feature branch.
const AnalysisDir = ".bushi/analysis"

var (
	ErrAnalysisExists = errors.New("an analysis with this name already exists; keep adding to it, or pick another name")
	ErrAnalysisName   = errors.New("an analysis name is 2-3 lowercase words joined by hyphens, as in analysis-document")
)

var analysisName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+){1,2}$`)

const analysisScaffold = `---
analysis: <name>
created: <created>
---

<!-- An analysis of one long investigation: it holds no tasks and no status. Tasks go in a task document, whose specs copy a decision's quoted words and cite it, as in (analysis D1). Agent reports go in .bushi/analysis/<name>/; only the claims a decision rests on become findings. -->

## Question

<!-- The user's question, verbatim, with its date. -->

## Findings

<!-- - F1 (read|run|web|inferred) <finding>, <source: path:line, command or URL> -->

## Decisions

<!-- - D1 <YYYY-MM-DD> <decision>. User: "<their words, verbatim>"; record a short reply ("yes") with the proposal it answers. A decision names the task that builds it once one exists. Save each decision to memory too, citing its D#. -->

## Discarded

<!-- - X1 <option>: <why, citing F# or D#> -->

## Open

<!-- - O1 <question>. Recommended: <option and reason>. Once a decision answers it, delete it and write answers O1 in the decision that answers it. -->

## Log

<!-- - L1 <YYYY-MM-DD> user: <what the user said after the question, verbatim>; the Log never repeats ## Question. Append-only. -->
`

// NewAnalysis writes the unfilled analysis document .bushi/analysis/<name>.md and excludes .bushi/ from git.
func NewAnalysis(repo, name, today string) (string, error) {
	if !analysisName.MatchString(name) {
		return "", ErrAnalysisName
	}
	path := filepath.Join(repo, AnalysisDir, name+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return "", ErrAnalysisExists
	}
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(strings.NewReplacer("<name>", name, "<created>", today).Replace(analysisScaffold))
	if err := errors.Join(werr, f.Close()); err != nil {
		return "", err
	}
	return path, EnsureExcluded(repo)
}
