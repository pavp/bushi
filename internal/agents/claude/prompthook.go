package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/pavp/bushi/internal/sessionstate"
	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/zones"
)

const promptKind = "prompts"

// UserPromptSubmit counts the main thread's prompts per session, with the time of the last one, and
// delivers a pending zone change; otherwise it prints nothing.
func UserPromptSubmit(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	// A claude --agent session's main thread carries agent_type but no agent_id; it may answer the plan.
	if input.AgentID == "" {
		if err := answerPlan(input.Cwd, input.Prompt); err != nil {
			logGate("user-prompt-submit", err)
		}
		markThread(input.Cwd, threads.Working, "")
	}
	if input.AgentType != "" {
		return nil
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	// Unreadable state restarts the count; returning its error would stall the counter until pruning.
	count, _, _ := Prompts(dir, input.SessionID)
	now := time.Now()
	if err := sessionstate.Put(dir, promptKind, input.SessionID, fmt.Sprintf("%d %d", count+1, now.Unix()), now); err != nil {
		return err
	}
	s := zoneMessage(zones.TakePending(dir, input.SessionID))
	if s == "" {
		return nil
	}
	return json.NewEncoder(out).Encode(hookOutput{SystemMessage: s, HookSpecificOutput: &hookSpecific{HookEventName: "UserPromptSubmit", AdditionalContext: s}})
}

// Prompts returns how many prompts the session's main thread has submitted and when the last one was.
func Prompts(dir, session string) (int, time.Time, error) {
	v, ok, err := sessionstate.Get(dir, promptKind, session)
	if err != nil || !ok {
		return 0, time.Time{}, err
	}
	var count int
	var at int64
	if _, err := fmt.Sscanf(v, "%d %d", &count, &at); err != nil {
		return 0, time.Time{}, fmt.Errorf("prompt state %q: %v", v, err)
	}
	return count, time.Unix(at, 0), nil
}
