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

// taskRules returns the rules for keeping a task document, which the instructions leave out.
func taskRules() string {
	rules, err := content.TaskDocumentRules()
	if err != nil {
		logGate(taskRulesState, err)
		return ""
	}
	return "Rules for keeping the task document:\n" + rules
}

// firstTaskRules returns the rules on the main thread's first call that finds a task document the session start
// did not announce, and "" afterwards or when the session cannot be told apart. Without a record every call would
// look like the first, so then only the command that creates the document gets them. Call it once nothing can keep
// its result from being sent.
func firstTaskRules(input agents.Event) string {
	if hostOf(input).TaskRulesInText || input.AgentType != "" || input.StateDir == "" || input.SessionID == "" {
		return ""
	}
	first, err := sessionstate.Claim(input.StateDir, taskRulesState, input.SessionID, time.Now())
	if first || err != nil && strings.Contains(input.Tool.Command, "bushi task new") {
		return taskRules()
	}
	return ""
}

// withTaskRules puts the rules before an announcement that names an active document, cutting the announcement to
// keep both within max bytes.
func withTaskRules(input agents.Event, text string, max int) string {
	if hostOf(input).TaskRulesInText || !strings.Contains(text, activeDocument) {
		return limitTo(text, max)
	}
	if input.StateDir != "" && input.SessionID != "" {
		_, _ = sessionstate.Claim(input.StateDir, taskRulesState, input.SessionID, time.Now())
	}
	rules := taskRules()
	return rules + limitTo(text, max-len(rules))
}
