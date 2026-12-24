package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

var doctorOnly = []check.Consumer{check.Doctor}

func finding(id string, level check.Level, message, remedy string) check.Finding {
	return check.Finding{ID: id, Level: level, Consumers: doctorOnly, Message: message, Remedy: remedy}
}

// Check is the install plan in read-only mode: it takes no lock, records no intent and writes nothing.
func Check(a Adapter, bushiPath string) []check.Finding {
	dir := a.ConfigDir()
	m, err := manifest.Load(dir)
	if err == nil {
		if _, statErr := os.Stat(manifest.Path(dir)); errors.Is(statErr, fs.ErrNotExist) {
			return unrecordedFindings(a, bushiPath, fmt.Sprintf("Bushi is not installed in %s", dir))
		}
	}
	switch {
	case errors.Is(err, manifest.ErrNewerSchema):
		return []check.Finding{finding("manifest", check.Fail, fmt.Sprintf("%s was written by a newer bushi", manifest.Path(dir)), "upgrade bushi")}
	case errors.Is(err, manifest.ErrCorrupt):
		return unrecordedFindings(a, bushiPath, fmt.Sprintf("%s is unreadable (%v)", manifest.Path(dir), err))
	case err != nil:
		return []check.Finding{finding("manifest", check.Fail, err.Error(), "check the permissions of "+manifest.Path(dir))}
	}
	out := []check.Finding{finding("manifest", check.OK, fmt.Sprintf("%s readable (schema %d)", manifest.Path(dir), m.Schema), "")}

	if len(m.Pending) > 0 {
		out = append(out, finding("install-pending", check.Warn, "an install was interrupted or is still running", "run "+a.InstallCommand()+" once no other install is running"))
	} else {
		out = append(out, finding("install-pending", check.OK, "no interrupted install", ""))
	}
	if digest, err := content.Digest(a.RenderVersion()); err == nil && digest != m.Digest {
		out = append(out, finding("install-skew", check.Warn, "the install was written by a different bushi version than this one", "run "+a.InstallCommand()))
	} else if err == nil {
		out = append(out, finding("install-skew", check.OK, "installed by this bushi version", ""))
	}

	cfg, err := config.LoadFor(dir, a.Features().OwnEfforts)
	if err != nil {
		remedy := "fix or remove " + config.Path(dir)
		if errors.Is(err, config.ErrNewerSchema) {
			remedy = "upgrade bushi"
		}
		return append(out,
			finding("config", check.Fail, err.Error(), remedy),
			finding("artifacts", check.Warn, "not checked: the opt-outs in the Bushi config are unknown", "fix the config first"))
	}
	out = append(out, finding("config", check.OK, "Bushi config readable", ""))
	return append(out, artifactFindings(a, bushiPath, cfg, m)...)
}

func artifactFindings(a Adapter, bushiPath string, cfg *config.Config, m *manifest.Manifest) []check.Finding {
	desired, err := desiredFor(a, bushiPath, cfg)
	if err != nil {
		return []check.Finding{finding("artifacts", check.Fail, err.Error(), "report this as a Bushi bug")}
	}
	decisions, err := classify(desired, m)
	if err != nil {
		return []check.Finding{finding("artifacts", check.Fail, err.Error(), "fix the JSON in that file, then run "+a.InstallCommand())}
	}
	var out, hooks []check.Finding
	ok := 0
	for _, d := range decisions {
		if f, isHook := hookFinding(d, bushiPath, a.InstallCommand()); isHook {
			hooks = append(hooks, f)
			if f.Level != check.OK {
				continue
			}
		}
		level, text, remedy := artifactState(d.State, a.InstallCommand())
		if d.State == plan.Update && d.Desired.Reclaim && handChanged(d, m) {
			text = "changed by hand; the next " + a.InstallCommand() + " writes it again"
		}
		if level == check.OK || d.State == plan.Foreign && matchesDesired(*d.Desired) {
			ok++
			continue
		}
		file := d.Recorded
		if d.Desired != nil {
			file = &d.Desired.Entry
		}
		out = append(out, finding("artifacts", level, fmt.Sprintf("%s (%s): %s", d.ID(), file.File, text), remedy))
	}
	if len(out) == 0 {
		out = append(out, finding("artifacts", check.OK, fmt.Sprintf("%d artifacts as Bushi wrote them", ok), ""))
	}
	return append(out, hooks...)
}

// hookFinding looks up a Bushi hook by the command the manifest recorded, since a moved binary
// renders a different command and would otherwise read as a missing hook.
func hookFinding(d plan.Decision, bushiPath, command string) (check.Finding, bool) {
	if d.Desired == nil || d.Desired.Kind != manifest.KindJSONElement || !content.IsBushiHookCommand(d.Desired.Match) {
		return check.Finding{}, false
	}
	current := finding("hook-path", check.OK, fmt.Sprintf("%s runs %s", d.ID(), bushiPath), "")
	if d.Recorded == nil || d.Recorded.Match == d.Desired.Match {
		return current, true
	}
	if obs, err := observe(*d.Recorded); err != nil || !obs.Present {
		return current, true
	}
	recorded := content.HookBinary(d.Recorded.Match)
	if _, err := os.Stat(recorded); err != nil {
		return finding("hook-path", check.Fail, fmt.Sprintf("%s runs %s, which does not exist, so the hook fails", d.ID(), recorded), "run "+command+" with the bushi you use now"), true
	}
	return finding("hook-path", check.Warn, fmt.Sprintf("%s runs %s, not this bushi (%s)", d.ID(), recorded, bushiPath), "run "+command+" with the bushi you want the hooks to run"), true
}

// matchesDesired reports a value Bushi did not record but that is already exactly Bushi's, such as a
// deny rule present before a seed was skipped: nothing would change, so there is nothing to fix.
func matchesDesired(d plan.Desired) bool {
	obs, err := observe(d.Entry)
	return err == nil && obs.Present && obs.Hash == d.Hash
}

// handChanged reports a recorded value that differs from what Bushi wrote, rather than one Bushi's new version changes.
func handChanged(d plan.Decision, m *manifest.Manifest) bool {
	obs, err := observe(d.Desired.Entry)
	return err == nil && obs.Present && !m.Owns(d.ID(), obs.Hash)
}

func artifactState(s plan.State, command string) (check.Level, string, string) {
	converge := "run " + command
	switch s {
	case plan.Missing:
		return check.Fail, "missing", converge
	case plan.Create:
		return check.Warn, "not installed yet", converge
	case plan.Update:
		return check.Warn, "outdated", converge
	case plan.Overwrite:
		return check.Warn, "holds another value that install replaces, keeping it for uninstall", converge
	case plan.Modified:
		return check.Warn, "changed by hand; Bushi leaves it as it is", "undo the change and run " + command + " to get Bushi's version back"
	case plan.Foreign:
		return check.Warn, "holds a value Bushi does not own; Bushi leaves it as it is", "remove it and run " + command + " to use Bushi's"
	case plan.Retire:
		return check.Warn, "no longer part of Bushi", converge
	case plan.RetiredModified:
		return check.Warn, "no longer part of Bushi and changed by hand; Bushi leaves it", "remove it by hand if you do not need it"
	}
	return check.OK, "", ""
}

// unrecordedFindings reports what looks like Bushi's when no manifest proves ownership.
func unrecordedFindings(a Adapter, bushiPath, reason string) []check.Finding {
	converge := "run " + a.InstallCommand()
	found, err := unrecorded(a, bushiPath)
	if err != nil {
		return []check.Finding{finding("manifest", check.Fail, reason, converge), finding("manifest", check.Fail, err.Error(), "fix that file")}
	}
	if len(found) == 0 {
		return []check.Finding{finding("manifest", check.Fail, reason, converge)}
	}
	out := []check.Finding{finding("manifest", check.Fail, reason+", but Bushi artifacts are present and Bushi cannot prove it owns them", "remove them by hand, then "+converge)}
	for _, d := range found {
		out = append(out, finding("manifest", check.Fail, fmt.Sprintf("%s (%s)", d.ID, d.File), "remove it by hand"))
	}
	return out
}
