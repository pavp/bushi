package claude

import (
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/hooklog"
)

// rule names what a hook refused a call by, in the denial ledger and in bushi doctor. The ids are stable:
// a reworded refusal keeps its id.
type rule string

const (
	ruleCommitStagedFirst       rule = "commit-staged-first"
	ruleCommitConflictMarkers   rule = "commit-conflict-markers"
	ruleCommitSliceBudget       rule = "commit-slice-budget"
	ruleCommitSubject           rule = "commit-subject"
	ruleCommitRiskTrailer       rule = "commit-risk-trailer"
	ruleCommitDefaultBranch     rule = "commit-default-branch"
	ruleCommitDefaultBranchRisk rule = "commit-default-branch-risk"
	ruleCommitIdentity          rule = "commit-identity"
	ruleCommitSecrets           rule = "commit-secrets"
	ruleCommitTestsUnstaged     rule = "commit-tests-unstaged"
	ruleCommitTestWeakened      rule = "commit-test-weakened"
	rulePlanGate                rule = "plan-gate"
	rulePushScope               rule = "push-scope"
	rulePublishUnverified       rule = "publish-unverified"
	ruleGitClean                rule = "git-clean-bushi"
	ruleGitDiscard              rule = "git-discard-uncommitted"
	ruleBushiState              rule = "bushi-state"
	ruleLaunchPrompt            rule = "launch-prompt"
	ruleLaunchStaleDocument     rule = "launch-stale-document"
	ruleLaunchContradiction     rule = "launch-contradiction"
	ruleLaunchSurfaces          rule = "launch-surfaces"
	ruleWriterSurfaces          rule = "writer-surfaces"
	ruleVerifierRecheckLimit    rule = "verifier-recheck-limit"
	ruleStopRisk                rule = "stop-risk-line"
	ruleStopVerifier            rule = "stop-verifier-bound"
	ruleStopSubstack            rule = "stop-substack"
	ruleTaskDocument            rule = "task-document-invalid"
)

// problem is one reason a hook refuses a call, with the rule it applies.
type problem struct {
	rule rule
	text string
}

// problemsOf tags each text with r.
func problemsOf(r rule, texts ...string) []problem {
	out := make([]problem, 0, len(texts))
	for _, t := range texts {
		out = append(out, problem{r, t})
	}
	return out
}

// joinProblems joins the problems' texts with sep.
func joinProblems(ps []problem, sep string) string {
	texts := make([]string, len(ps))
	for i, p := range ps {
		texts[i] = p.text
	}
	return strings.Join(texts, sep)
}

func rulesOf(ps []problem) []rule {
	out := make([]rule, len(ps))
	for i, p := range ps {
		out[i] = p.rule
	}
	return out
}

// refusal is the PreToolUse output that denies the call with reason.
func refusal(reason string) hookOutput {
	return hookOutput{HookSpecificOutput: &hookSpecific{
		HookEventName: "PreToolUse", PermissionDecision: "deny", PermissionDecisionReason: limit(reason),
	}}
}

// deny writes o, the hook's deny or block, and appends one ledger line per distinct rule. A ledger
// failure goes to the hook log and never changes o.
func deny(out io.Writer, input hookInput, event string, rules []rule, o hookOutput) error {
	if dir, err := configDir(); err == nil {
		now := time.Now().UTC()
		var ds []hooklog.Denial
		seen := map[rule]bool{}
		for _, r := range rules {
			if !seen[r] {
				seen[r] = true
				ds = append(ds, hooklog.Denial{Time: now, Session: input.SessionID, Event: event, Rule: string(r), AgentType: input.AgentType})
			}
		}
		if err := hooklog.AppendDenials(dir, ds); err != nil {
			_ = hooklog.Append(dir, now, event, "denial ledger: "+err.Error())
		}
	}
	return json.NewEncoder(out).Encode(o)
}
