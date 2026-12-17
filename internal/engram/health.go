package engram

import (
	"context"
	"fmt"
	"net/url"

	"github.com/pavp/bushi/internal/check"
)

// version reads the running server's version from /health within responseBudget.
func (s Server) version(ctx context.Context) (string, error) {
	h, err := s.health(ctx)
	return h.Version, err
}

// Finding compares the running Engram server's version with the engram CLI's. The plugin starts a
// server only when none answers, so after an upgrade the old one keeps serving every session.
func (s Server) Finding(ctx context.Context, cli string) check.Finding {
	f := check.Finding{ID: "engram-server", Level: check.OK, Consumers: []check.Consumer{check.Doctor}}
	v, err := s.version(ctx)
	switch {
	case err != nil || v == "":
		f.Message = "no Engram server answered at " + s.where() + "; the next Claude Code session starts one"
	case v != cli:
		f.Level = check.Warn
		f.Message = fmt.Sprintf("the Engram server at %s runs %s while engram is %s; sessions keep using %s until it restarts", s.where(), v, cli, v)
		f.Remedy = staleRemedy(s)
	default:
		f.Message = fmt.Sprintf("the Engram server runs %s, the same as engram", v)
	}
	return f
}

// StaleNote is the warning bushi upgrade prints when the server still runs another version than cli.
func (s Server) StaleNote(ctx context.Context, cli string) string {
	v, err := s.version(ctx)
	if err != nil || v == "" || v == cli {
		return ""
	}
	return fmt.Sprintf("the Engram server at %s still runs %s, not engram %s: %s", s.where(), v, cli, staleRemedy(s))
}

func (s Server) where() string {
	if s.Socket != "" {
		return s.Socket
	}
	return s.URL
}

// staleRemedy points a local TCP server to bushi engram restart; servers reached otherwise get ManualSteps.
func staleRemedy(s Server) string {
	if s.local() {
		return "finish the sessions that are saving memory, then run bushi engram restart; until the new server answers, open sessions cannot save memory"
	}
	return ManualSteps(s)
}

func (s Server) local() bool {
	u, err := url.Parse(s.URL)
	return !s.External && s.Socket == "" && err == nil && u.Port() != "" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")
}

// ManualSteps restarts the server by hand: the stop command only for a local TCP port, the one case where
// the listener is found by port. Only the next session's Engram hook starts the new version, and Engram
// denies memory writes in every open session while no server answers.
func ManualSteps(s Server) string {
	if u, _ := url.Parse(s.URL); s.local() {
		return fmt.Sprintf("finish the sessions that are saving memory, stop it with kill $(lsof -tiTCP:%s -sTCP:LISTEN), then start a new Claude Code session, which starts the new one; until then open sessions cannot save memory", u.Port())
	}
	return "restart it with the tool that started it"
}
