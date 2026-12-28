package claude

import (
	"io"

	"github.com/pavp/bushi/internal/agents"
)

// answer runs h on one Claude Code payload of the event named name and writes its decision.
func answer(name string, h agents.Handler, in io.Reader, out io.Writer) error {
	input, err := DecodeEvent(name, in)
	if err != nil {
		return err
	}
	d, err := h(input)
	if err != nil {
		return err
	}
	return EncodeDecision(name, d, out)
}

// The functions below are Claude Code's hook entries: each handler behind its wire format.

func PreToolUseBash(in io.Reader, out io.Writer) error {
	return answer(agents.PreToolUse, GuardBash, in, out)
}

func PreToolUseEdit(in io.Reader, out io.Writer) error {
	return answer(agents.PreToolUse, GuardEdit, in, out)
}

func PreToolUseAgent(in io.Reader, out io.Writer) error {
	return answer(agents.PreToolUse, GuardAgent, in, out)
}

func PostToolUse(in io.Reader, out io.Writer) error {
	return answer(agents.PostToolUse, AfterEdit, in, out)
}

func PostToolUseBash(in io.Reader, out io.Writer) error {
	return answer(agents.PostToolUse, AfterBash, in, out)
}

func PostToolUseWorktree(in io.Reader, out io.Writer) error {
	return answer(agents.PostToolUse, AfterWorktree, in, out)
}

func PostToolBatch(in io.Reader, out io.Writer) error {
	return answer(agents.PostToolBatch, AfterBatch, in, out)
}

func PreCompact(in io.Reader, out io.Writer) error {
	return answer(agents.PreCompact, OnPreCompact, in, out)
}

func UserPromptSubmit(in io.Reader, out io.Writer) error {
	return answer(agents.UserPromptSubmit, OnPrompt, in, out)
}

func Stop(in io.Reader, out io.Writer) error {
	return answer(agents.Stop, OnStop, in, out)
}

func SessionStart(in io.Reader, out io.Writer) error {
	return answer(agents.SessionStart, OnSessionStart, in, out)
}

func SubagentStart(in io.Reader, out io.Writer) error {
	return answer(agents.SubagentStart, OnSubagentStart, in, out)
}

func SubagentStop(in io.Reader, out io.Writer) error {
	return answer(agents.SubagentStop, OnSubagentStop, in, out)
}
