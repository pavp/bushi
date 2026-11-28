package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/sessionstate"
)

type stopInput struct {
	hookInput
	StopHookActive       bool   `json:"stop_hook_active"`
	LastAssistantMessage string `json:"last_assistant_message"`
	BackgroundTasks      []any  `json:"background_tasks"`
}

// Stop checks the final message's Risk line when the work changed since the last check. It blocks
// only when the changed paths raise an item the line omits; a missing line gets a reminder.
func Stop(in io.Reader, out io.Writer) error {
	var input stopInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.StopHookActive || input.AgentType != "" || len(input.BackgroundTasks) > 0 {
		return nil
	}
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	base := risk.Base(root)
	changed, err := workChanged(root, base, input.SessionID)
	if err != nil || !changed {
		return err
	}
	paths, err := risk.ChangedPaths(root, base)
	if err != nil || len(paths) == 0 {
		return err
	}
	declared, found := risk.Declared(input.LastAssistantMessage)
	raised := risk.Classify(paths)
	if missing := risk.Missing(raised, declared); len(missing) > 0 {
		return json.NewEncoder(out).Encode(hookOutput{Decision: "block", Reason: missingReason(raised, missing)})
	}
	if found {
		return nil
	}
	msg := fmt.Sprintf("This turn changed %d paths since %s and the final message has no Risk line; close it with `Risk: item N (reason)` or `Risk: none`.", len(paths), base)
	return json.NewEncoder(out).Encode(hookOutput{HookSpecificOutput: &hookSpecific{HookEventName: "Stop", AdditionalContext: msg}})
}

// workChanged stores the work's fingerprint and reports whether it differs from the stored one; a
// session with none stored (no SessionStart seed) records it and stays silent.
func workChanged(root, base, session string) (bool, error) {
	dir, err := configDir()
	if err != nil {
		return false, err
	}
	fp, err := risk.Fingerprint(root, base)
	if err != nil {
		return false, err
	}
	prev, ok, err := sessionstate.Get(dir, "stop", session)
	if err != nil || prev == fp {
		return false, err
	}
	return ok, sessionstate.Put(dir, "stop", session, fp, time.Now())
}

func seedFingerprint(root, session string) {
	dir, err := configDir()
	if err != nil {
		return
	}
	if fp, err := risk.Fingerprint(root, risk.Base(root)); err == nil {
		_ = sessionstate.Put(dir, "stop", session, fp, time.Now())
	}
}

func missingReason(raised []risk.Finding, missing []int) string {
	byItem := map[int][]string{}
	for _, f := range raised {
		if slices.Contains(missing, f.Item) {
			byItem[f.Item] = append(byItem[f.Item], f.Class+": "+f.Path)
		}
	}
	var b strings.Builder
	b.WriteString("The changed paths raise high-risk items the Risk line omits; add them to the Risk line before finishing:\n")
	for _, item := range slices.Sorted(maps.Keys(byItem)) {
		fmt.Fprintf(&b, "Risk: item %d (%s)\n", item, strings.Join(byItem[item], ", "))
	}
	return limit(b.String())
}
