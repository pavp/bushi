package main

import (
	"io"
	"os"
	"strings"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/agents/pi"
)

// piHook answers one event Bushi's Pi extension relays with the handler Claude Code's hooks use for it.
func piHook(name string, in io.Reader, out io.Writer) error {
	home, _ := os.UserHomeDir()
	dir, err := pi.ResolveDir(os.Getenv, home)
	if err != nil {
		return err
	}
	if name == "autocompact" {
		return pi.Autocompact(in, out, dir)
	}
	if name == "permissions" {
		return pi.Permissions(in, out, dir)
	}
	e, ok, err := pi.DecodeEvent(name, in, dir)
	if err != nil || !ok {
		return err
	}
	var d agents.Decision
	var notice string
	var question *agents.Question
	if e.Name == agents.PreToolUse {
		var refused bool
		d, refused, notice = pi.CheckPermissions(e)
		question = d.Question
		if !refused {
			d, refused = pi.CheckBackground(e)
		}
		if !refused {
			d, refused = pi.CheckLaunch(e)
		}
		guarded := e.Tool.Command != "" || e.Tool.FilePath != "" || e.Tool.SubagentType != ""
		if refused || !guarded {
			d.UserMessage, d.Question = notice, question
			return pi.EncodeDecision(d, out)
		}
	}
	if d, err = piHandler(e)(e); err != nil {
		return err
	}
	if e.Name == agents.SessionStart {
		d.PermissionMode, notice = pi.StartMode(dir)
	}
	d.UserMessage, d.Question = strings.Trim(d.UserMessage+"\n"+notice, "\n"), question
	return pi.EncodeDecision(d, out)
}

func piHandler(e agents.Event) agents.Handler {
	shell := e.Tool.Command != ""
	switch {
	case e.Name == agents.PreToolUse && shell:
		return claude.GuardBash
	case e.Name == agents.PreToolUse && e.Tool.SubagentType != "":
		return claude.GuardAgent
	case e.Name == agents.PreToolUse:
		return claude.GuardEdit
	case e.Name == agents.PostToolUse && shell:
		return claude.AfterBash
	case e.Name == agents.PostToolUse:
		return claude.AfterEdit
	case e.Name == agents.SessionStart:
		return claude.OnSessionStart
	case e.Name == agents.Stop:
		return claude.OnStop
	case e.Name == agents.SubagentStart:
		return claude.OnSubagentStart
	case e.Name == agents.SubagentStop:
		return claude.OnSubagentStop
	case e.Name == agents.PostToolBatch:
		return claude.AfterBatch
	case e.Name == agents.PreCompact:
		return claude.OnPreCompact
	case e.Name == agents.ContextReport:
		return claude.OnContextReport
	default:
		return claude.OnPrompt
	}
}
