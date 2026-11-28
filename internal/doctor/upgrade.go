package doctor

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/selfupdate"
)

// Upgrade describes the running bushi for the upgrade checks; an empty Resolved skips them.
type Upgrade struct {
	Version  string
	Resolved string
	LookPath func(string) (string, error)
}

func upgradeFindings(u Upgrade) []check.Finding {
	in := selfupdate.DetectMethod(u.Resolved, u.Version, u.LookPath, selfupdate.Writable)
	method := check.Finding{ID: "upgrade-method", Level: check.OK, Consumers: doctorOnly}
	switch in.Method {
	case selfupdate.Brew:
		method.Message = fmt.Sprintf("bushi upgrade replaces %s with brew upgrade %s", u.Resolved, selfupdate.Formula)
	case selfupdate.Release:
		method.Message = fmt.Sprintf("bushi upgrade replaces %s from the release download", u.Resolved)
	default:
		method.Level, method.Message, method.Remedy = check.Warn, "bushi upgrade cannot replace this bushi: "+in.Reason, in.Command
	}
	out := []check.Finding{method}
	type leftover struct{ path, remedy string }
	candidates := []leftover{{u.Resolved, "remove it, or run bushi upgrade, which removes it first"}}
	if p, err := u.LookPath("engram"); err == nil {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		candidates = append(candidates, leftover{p, "remove it"})
	}
	for _, c := range candidates {
		if _, err := os.Stat(c.path + ".new"); err == nil {
			out = append(out, check.Finding{ID: "upgrade-leftover", Level: check.Warn, Consumers: doctorOnly,
				Message: fmt.Sprintf("%s.new is left from an interrupted upgrade", c.path), Remedy: c.remedy})
		}
	}
	if len(out) == 1 {
		out = append(out, check.Finding{ID: "upgrade-leftover", Level: check.OK, Consumers: doctorOnly, Message: "no file left from an interrupted upgrade"})
	}
	return out
}
