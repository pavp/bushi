package main

import (
	"io"
	"os"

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
	e, ok, err := pi.DecodeEvent(name, in, dir)
	if err != nil || !ok {
		return err
	}
	if d, refused := pi.RefuseFileURL(e); refused {
		return pi.EncodeDecision(d, out)
	}
	d, err := piHandler(e)(e)
	if err != nil {
		return err
	}
	return pi.EncodeDecision(d, out)
}

func piHandler(e agents.Event) agents.Handler {
	shell := e.Tool.Command != ""
	switch {
	case e.Name == agents.PreToolUse && shell:
		return claude.GuardBash
	case e.Name == agents.PreToolUse:
		return claude.GuardEdit
	case e.Name == agents.PostToolUse && shell:
		return claude.AfterBash
	case e.Name == agents.PostToolUse:
		return claude.AfterEdit
	case e.Name == agents.SessionStart:
		return claude.OnSessionStart
	default:
		return claude.OnPrompt
	}
}
