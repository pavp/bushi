// Package doctor reports, without writing anything, whether Bushi works as installed.
package doctor

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/install"
)

type Options struct {
	Adapter   install.Adapter
	BushiPath string
	// Path is the PATH value searched for duplicate bushi binaries; empty skips the check.
	Path string
	// Engram runs read-only engram commands; a zero value skips the Engram checks.
	Engram engram.Deps
	// RecordDir locates an engram Bushi downloaded off PATH.
	RecordDir string
	Upgrade   Upgrade
	// Dir is the directory doctor runs in; its repository's worktrees get the pending risk declarations
	// check, and an empty Dir skips it.
	Dir string
}

type Report struct {
	Findings []check.Finding
}

// Run gathers every doctor finding; an error means doctor itself could not run.
func Run(opts Options) (Report, error) {
	findings := install.Check(opts.Adapter, opts.BushiPath)
	findings = append(findings, opts.Adapter.RuntimeChecks(opts.BushiPath)...)
	if opts.Path != "" {
		findings = append(findings, pathFinding(opts.Path))
	}
	findings = append(findings, hookLogFinding(opts.Adapter.ConfigDir(), time.Now()), denialFinding(opts.Adapter.ConfigDir(), time.Now()))
	findings = append(findings, engramFindings(opts)...)
	if opts.RecordDir != "" {
		findings = append(findings, staleFinding(opts.RecordDir))
	}
	if opts.Dir != "" {
		findings = append(findings, pendingFindings(opts.Dir)...)
	}
	if opts.Upgrade.Resolved != "" {
		findings = append(findings, upgradeFindings(opts.Upgrade)...)
	}
	return Report{Findings: check.For(nameRuntime(findings, opts.Adapter.RuntimeID()), check.Doctor)}, nil
}

// nameRuntime adds --runtime to the install commands the findings suggest, for a runtime other than the default.
func nameRuntime(findings []check.Finding, runtimeID string) []check.Finding {
	if runtimeID == install.DefaultRuntime {
		return findings
	}
	for i := range findings {
		findings[i].Remedy = strings.ReplaceAll(findings[i].Remedy, "bushi install", "bushi install --runtime "+runtimeID)
	}
	return findings
}

func (r Report) Failed() bool {
	for _, f := range r.Findings {
		if f.Level == check.Fail {
			return true
		}
	}
	return false
}

type group struct {
	id       string
	level    check.Level
	findings []check.Finding
}

// groups keeps the first-seen order of check ids; a group takes its worst level.
func (r Report) groups() []*group {
	var out []*group
	byID := map[string]*group{}
	for _, f := range r.Findings {
		g := byID[f.ID]
		if g == nil {
			g = &group{id: f.ID, level: check.OK}
			byID[f.ID] = g
			out = append(out, g)
		}
		g.findings = append(g.findings, f)
		if rank(f.Level) > rank(g.level) {
			g.level = f.Level
		}
	}
	return out
}

func rank(l check.Level) int {
	switch l {
	case check.Fail:
		return 2
	case check.Warn:
		return 1
	}
	return 0
}

// WriteText prints one line per check, the findings of a check with several below it, then a summary.
func (r Report) WriteText(w io.Writer) {
	groups := r.groups()
	width := 0
	for _, g := range groups {
		width = max(width, len(g.id))
	}
	counts := map[check.Level]int{}
	for _, g := range groups {
		counts[g.level]++
		head := fmt.Sprintf("%-6s%-*s", g.level, width+2, g.id)
		if len(g.findings) == 1 {
			fmt.Fprintf(w, "%s%s\n", head, g.findings[0].Message)
			writeRemedy(w, g.findings[0])
			continue
		}
		fmt.Fprintf(w, "%s%d findings\n", head, len(g.findings))
		for _, f := range g.findings {
			fmt.Fprintf(w, "%s%s\n", strings.Repeat(" ", 8), f.Message)
			writeRemedy(w, f)
		}
	}
	fmt.Fprintf(w, "\n%d ok, %d warn, %d fail\n", counts[check.OK], counts[check.Warn], counts[check.Fail])
}

// JSONSchema versions the --json output; bump it when a field changes meaning or goes away.
const JSONSchema = 1

type jsonFinding struct {
	ID      string      `json:"id"`
	Level   check.Level `json:"level"`
	Message string      `json:"message"`
	Remedy  string      `json:"remedy,omitempty"`
}

func (r Report) WriteJSON(w io.Writer) error {
	out := struct {
		Schema   int           `json:"schema"`
		Failed   bool          `json:"failed"`
		Findings []jsonFinding `json:"findings"`
	}{JSONSchema, r.Failed(), []jsonFinding{}}
	for _, f := range r.Findings {
		out.Findings = append(out.Findings, jsonFinding{f.ID, f.Level, f.Message, f.Remedy})
	}
	return json.NewEncoder(w).Encode(out)
}

func writeRemedy(w io.Writer, f check.Finding) {
	if f.Remedy != "" {
		fmt.Fprintf(w, "%sfix: %s\n", strings.Repeat(" ", 10), f.Remedy)
	}
}
