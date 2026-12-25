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

// recordTaskRules records that the session got the rules.
func recordTaskRules(input agents.Event) error {
	return sessionstate.Put(input.StateDir, taskRulesState, input.SessionID, "sent", time.Now())
}

// firstTaskRules returns the rules on the main thread's first call that finds a task document the session start
// did not announce, and "" afterwards or when the session cannot be told apart. Without a record every call would
// look like the first, so then only the command that creates the document gets them. Call it once nothing can keep
// its result from being sent.
func firstTaskRules(input agents.Event) string {
	if input.AgentType != "" || input.StateDir == "" || input.SessionID == "" {
		return ""
	}
	_, sent, err := sessionstate.Get(input.StateDir, taskRulesState, input.SessionID)
	if sent {
		return ""
	}
	if err == nil {
		err = recordTaskRules(input)
	}
	if err != nil && !strings.Contains(input.Tool.Command, "bushi task new") {
		return ""
	}
	return taskRules()
}

// withTaskRules puts the rules before an announcement that names an active document, cutting the announcement to
// keep both within max bytes.
func withTaskRules(input agents.Event, text string, max int) string {
	if !strings.Contains(text, activeDocument) {
		return limitTo(text, max)
	}
	if input.StateDir != "" && input.SessionID != "" {
		_ = recordTaskRules(input)
	}
	rules := taskRules()
	return rules + limitTo(text, max-len(rules))
}
