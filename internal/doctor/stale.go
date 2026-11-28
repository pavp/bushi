package doctor

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

// staleFinding lists recorded installs whose manifest is gone; doctor reports them and never prunes.
func staleFinding(recordDir string) check.Finding {
	f := check.Finding{ID: "stale-installs", Level: check.Warn, Consumers: doctorOnly}
	r, err := globalrecord.Load(recordDir)
	if err != nil {
		f.Message, f.Remedy = fmt.Sprintf("the global record is unreadable (%v)", err), "fix or delete "+globalrecord.Path(recordDir)
		return f
	}
	var stale []string
	for _, i := range r.Installs {
		if _, err := os.Stat(manifest.Path(i.ConfigDir)); err != nil {
			stale = append(stale, i.ConfigDir)
		}
	}
	if len(stale) == 0 {
		f.Level, f.Message = check.OK, fmt.Sprintf("%d recorded install(s), none stale", len(r.Installs))
		return f
	}
	f.Message = "the global record lists installs without a manifest: " + strings.Join(stale, ", ")
	f.Remedy = "run bushi install or bushi uninstall in any config directory to drop them"
	return f
}

type InstallReport struct {
	ConfigDir string
	Report    Report
}

// WriteAllJSON is the --all form: one entry per recorded install, failed when any install failed.
func WriteAllJSON(w io.Writer, reports []InstallReport) error {
	type install struct {
		ConfigDir string        `json:"configDir"`
		Failed    bool          `json:"failed"`
		Findings  []jsonFinding `json:"findings"`
	}
	out := struct {
		Schema   int       `json:"schema"`
		Failed   bool      `json:"failed"`
		Installs []install `json:"installs"`
	}{Schema: JSONSchema, Installs: []install{}}
	for _, r := range reports {
		i := install{ConfigDir: r.ConfigDir, Failed: r.Report.Failed(), Findings: []jsonFinding{}}
		for _, f := range r.Report.Findings {
			i.Findings = append(i.Findings, jsonFinding{f.ID, f.Level, f.Message, f.Remedy})
		}
		out.Failed = out.Failed || i.Failed
		out.Installs = append(out.Installs, i)
	}
	return json.NewEncoder(w).Encode(out)
}
