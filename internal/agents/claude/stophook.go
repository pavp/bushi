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

// Stop checks the final message's Risk line, with the Risk trailers of the branch's commits, when the work
// changed since the last check. It blocks when the changed paths raise an item neither declares, and once
// when the high-risk work-unit commits since the last passing bushi-verifier verdict reach the bound, unless
// a bushi-verifier started on HEAD still runs in the background; a missing declaration only tells the user,
// because Stop additionalContext would make Claude reply once more. Pending background tasks skip nothing,
// since most delegated turns end with one.
func Stop(in io.Reader, out io.Writer) error {
	var input stopInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.StopHookActive || input.AgentType != "" {
		return nil
	}
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	block, notice, err := riskLine(root, input)
	if err != nil {
		return err
	}
	if v := verifierReason(root, len(input.BackgroundTasks) > 0); v != "" {
		block = strings.TrimPrefix(block+"\n"+v, "\n")
	}
	if block != "" {
		return json.NewEncoder(out).Encode(hookOutput{Decision: "block", Reason: limit(block)})
	}
	if notice != "" {
		return json.NewEncoder(out).Encode(hookOutput{SystemMessage: notice})
	}
	return nil
}

// riskLine returns the block reason for raised items that neither the Risk line nor the branch's Risk
// trailers declare, or the notice when neither exists, when the work changed since the last check.
func riskLine(root string, input stopInput) (block, notice string, err error) {
	base := risk.Base(root)
	changed, err := workChanged(root, base, input.SessionID)
	if err != nil || !changed {
		return "", "", err
	}
	paths, err := risk.ChangedPaths(root, base)
	if err != nil || len(paths) == 0 {
		return "", "", err
	}
	declared, found := risk.Declared(input.LastAssistantMessage)
	if items, ok := branchTrailers(root, base); ok {
		declared, found = append(declared, items...), true
	}
	raised := risk.Classify(paths)
	if missing := risk.Missing(raised, declared); len(missing) > 0 {
		return missingReason(raised, missing), "", nil
	}
	if found {
		return "", "", nil
	}
	return "", stamp("the branch changed %d paths since %s; the path check raised no high-risk item, and there is no Risk line in the reply or the branch's commits.", len(paths), base), nil
}

// branchTrailers returns the items the Risk trailers of the branch's own commits since base declare, and
// whether any commit has one.
func branchTrailers(root, base string) ([]int, bool) {
	out, err := gitOutput(root, "log", "--first-parent", "--no-merges", "--format=%B%x00", base+"..HEAD")
	if err != nil {
		return nil, false
	}
	var items []int
	found := false
	for _, message := range strings.Split(out, "\x00") {
		if declared, ok := risk.Trailer(message); ok {
			items, found = append(items, declared...), true
		}
	}
	return items, found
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
	b.WriteString(stamp("the changed paths raise high-risk items neither the Risk line nor the branch's Risk trailers declare; add them to the Risk line before finishing:\n"))
	for _, item := range slices.Sorted(maps.Keys(byItem)) {
		fmt.Fprintf(&b, "Risk: item %d (%s)\n", item, strings.Join(byItem[item], ", "))
	}
	return limit(b.String())
}
