package doctor

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/jsonedit"
)

const engramCheckTimeout = 5 * time.Second

var doctorOnly = []check.Consumer{check.Doctor}

// engramFindings are warnings at most: Bushi works without memory, so Engram never fails doctor.
func engramFindings(opts Options) []check.Finding {
	if opts.Engram.Run == nil || opts.Adapter.Features().NoMemory {
		return nil
	}
	cfg, err := config.LoadFor(opts.Adapter.ConfigDir(), opts.Adapter.Features().OwnEfforts)
	if err != nil {
		return []check.Finding{{ID: "engram", Level: check.Warn, Consumers: doctorOnly, Message: "not checked: the opt-outs in the Bushi config are unknown", Remedy: "fix the config first"}}
	}
	if cfg.OptedOut(config.OptOutEngram) {
		return []check.Finding{{ID: "engram", Level: check.OK, Consumers: doctorOnly, Message: "Engram is opted out (--no-engram)"}}
	}
	ctx := context.Background()
	b := engram.Detect(ctx, opts.Engram.Run, opts.Engram.LookPath)
	if b.Status == engram.Missing && opts.RecordDir != "" {
		if d, ok := engram.Downloaded(ctx, opts.Engram.Run, engram.BinDir(opts.RecordDir)); ok {
			b = d
		}
	}
	found := b.Finding()
	found.Remedy = strings.Replace(found.Remedy, "run bushi install again", "run "+opts.Adapter.InstallCommand()+" again", 1)
	out := []check.Finding{found}
	pluginFile, _, _ := opts.Adapter.EngramPluginFile("", "")
	if b.Status == engram.Current || b.Status == engram.BelowFloor {
		if pluginFile == "" {
			out = append(out, modeFinding(ctx, opts, b.Path))
		}
		if opts.Engram.Server != nil {
			f := opts.Engram.Server.Finding(ctx, b.Version)
			if product := opts.Adapter.Features().Vocabulary.Product; product != "" {
				f.Message, f.Remedy = strings.ReplaceAll(f.Message, "Claude Code", product), strings.ReplaceAll(f.Remedy, "Claude Code", product)
			}
			out = append(out, f)
		}
	}
	out = append(out, pluginFinding(opts, pluginFile))
	if pluginFile != "" {
		// A plugin of one file runs no shell hooks, and its rules do not follow the protocol mode.
		return out
	}
	return append(out, toolsFinding(opts), duplicateFinding(opts))
}

func modeFinding(ctx context.Context, opts Options, engramPath string) check.Finding {
	slug := opts.Adapter.RuntimeID()
	f := check.Finding{ID: "engram-protocol-mode", Level: check.Warn, Consumers: doctorOnly}
	res, err := opts.Engram.Run(ctx, []string{engramPath, "protocol-mode", slug}, engramCheckTimeout)
	mode := strings.TrimSpace(string(res.Stdout))
	switch {
	case err != nil || mode == "":
		f.Message, f.Remedy = fmt.Sprintf("could not read the Engram protocol mode for %s (%v)", slug, err), "run engram protocol-mode "+slug
	case mode != "slim":
		f.Message = fmt.Sprintf("the Engram protocol mode for %s is %s, not slim, so each session loads the longer memory rules", slug, mode)
		f.Remedy = "run bushi install to set it back to slim"
	default:
		f.Level, f.Message = check.OK, "Engram protocol mode for "+slug+" is slim"
	}
	return f
}

func pluginFinding(opts Options, file string) check.Finding {
	if v, ok := opts.Adapter.EngramPlugin(); ok {
		message := "Engram plugin " + v
		if file != "" {
			message = "Engram's plugin is " + file
		}
		return check.Finding{ID: "engram-plugin", Level: check.OK, Consumers: doctorOnly, Message: message}
	}
	return check.Finding{ID: "engram-plugin", Level: check.Warn, Consumers: doctorOnly,
		Message: "the Engram plugin is not installed in " + opts.Adapter.ConfigDir() + ", so sessions get no memory context",
		Remedy:  "run " + opts.Adapter.InstallCommand()}
}

func toolsFinding(opts Options) check.Finding {
	var missing []string
	for _, tool := range []string{"jq", "curl"} {
		if _, err := opts.Engram.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) == 0 {
		return check.Finding{ID: "engram-tools", Level: check.OK, Consumers: doctorOnly, Message: "jq and curl are on PATH"}
	}
	return check.Finding{ID: "engram-tools", Level: check.Warn, Consumers: doctorOnly,
		Message: strings.Join(missing, " and ") + map[bool]string{true: " are", false: " is"}[len(missing) > 1] + " not on PATH; the Engram plugin hooks need jq and curl",
		Remedy:  "install " + strings.Join(missing, " and ")}
}

func duplicateFinding(opts Options) check.Finding {
	mcp, _ := opts.Adapter.EngramMCP()
	direct := false
	if data, err := os.ReadFile(mcp.File); err == nil {
		_, direct, _ = jsonedit.Get(data, mcp.JSONPath)
	}
	if direct && opts.Adapter.EngramPluginShipsMCP() {
		return check.Finding{ID: "engram-duplicate", Level: check.Warn, Consumers: doctorOnly,
			Message: "engram is registered twice: the Engram plugin ships its own MCP server and " + mcp.File + " has a direct mcpServers.engram entry",
			Remedy:  "run bushi install, whose engram setup updates the plugin to one without its own server"}
	}
	return check.Finding{ID: "engram-duplicate", Level: check.OK, Consumers: doctorOnly, Message: "engram is registered once"}
}
