package claude

import (
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/sessionstate"
)

const (
	activeDocument = "Active task document for branch "
	taskRulesState = "task-rules"
)

// taskRules returns the rules for keeping a task document, which the instructions leave out, and records that
// the session got them. A failure to record only means they are sent again.
func taskRules(input agents.Event) string {
	rules, err := content.TaskDocumentRules()
	if err != nil {
		logGate(taskRulesState, err)
		return ""
	}
	if input.StateDir != "" && input.SessionID != "" {
		_ = sessionstate.Put(input.StateDir, taskRulesState, input.SessionID, "sent", time.Now())
	}
	return "Rules for keeping the task document:\n" + rules
}

// firstTaskRules returns the rules on the main thread's first call that finds a task document the session start
// did not announce, and "" afterwards or when the session cannot be told apart.
func firstTaskRules(input agents.Event) string {
	if input.AgentType != "" || input.StateDir == "" || input.SessionID == "" {
		return ""
	}
	if _, sent, err := sessionstate.Get(input.StateDir, taskRulesState, input.SessionID); err != nil || sent {
		return ""
	}
	return taskRules(input)
}

// withTaskRules puts the rules before an announcement that names an active document, cutting the announcement to
// keep both within max bytes.
func withTaskRules(input agents.Event, text string, max int) string {
	if !strings.Contains(text, activeDocument) {
		return limitTo(text, max)
	}
	rules := taskRules(input)
	return rules + limitTo(text, max-len(rules))
}
