package claude

import (
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/config"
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
	rulePlanChanged             rule = "plan-changed"
	rulePushScope               rule = "push-scope"
	rulePushDeleteBranch        rule = "push-delete-branch"
	rulePublishUnverified       rule = "publish-unverified"
	ruleMergeUnverified         rule = "merge-unverified"
	ruleGitClean                rule = "git-clean-bushi"
	ruleGitDiscard              rule = "git-discard-uncommitted"
	ruleBushiState              rule = "bushi-state"
	ruleSecretFiles             rule = "secret-files"
	ruleDestructiveCommand      rule = "destructive-command"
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

// refusal is the decision that denies the call with reason.
func refusal(reason string) agents.Decision {
	return agents.Decision{Deny: true, DenyReason: limit(reason)}
}

// noticeByDefault are the rules that only give a notice unless the config says otherwise: what they find can
// still be fixed after the call.
var noticeByDefault = []rule{
	ruleCommitConflictMarkers, ruleCommitSliceBudget, ruleCommitSubject, ruleCommitDefaultBranch, ruleCommitDefaultBranchRisk,
	ruleCommitTestsUnstaged, ruleCommitTestWeakened, ruleLaunchPrompt, ruleLaunchStaleDocument, ruleLaunchContradiction,
	ruleLaunchSurfaces, ruleTaskDocument, rulePlanChanged, rulePublishUnverified, rulePushDeleteBranch,
}

// offByDefault are the rules that say nothing unless the config sets a level: they ask for a form that no longer
// decides whether a commit runs.
var offByDefault = []rule{ruleCommitStagedFirst, ruleCommitRiskTrailer}

// byLevel sorts problems by the level of their rule, the config's or else the default: those that refuse the
// call and those that only give a notice; one that is off is dropped. A config that cannot be read sets none.
func byLevel(stateDir string, ps []problem) (refused, notices []problem) {
	if len(ps) == 0 {
		return nil, nil
	}
	cfg := &config.Config{}
	if stateDir != "" {
		if c, err := loadConfig(stateDir); err == nil {
			cfg = c
		}
	}
	for _, p := range ps {
		level := cfg.Controls[string(p.rule)]
		if level == "" && slices.Contains(noticeByDefault, p.rule) {
			level = "notice"
		}
		if level == "" && slices.Contains(offByDefault, p.rule) {
			level = "off"
		}
		switch level {
		case "off":
		case "notice":
			notices = append(notices, p)
		default:
			refused = append(refused, p)
		}
	}
	return refused, notices
}

// deny returns d, the hook's deny or block, after logging its rules.
func deny(input agents.Event, event string, rules []rule, d agents.Decision) (agents.Decision, error) {
	logRules(input, event, rules, false)
	return d, nil
}

// notify logs the notices and returns their text for the model, empty when there is none.
func notify(input agents.Event, event string, notices []problem) string {
	if len(notices) == 0 {
		return ""
	}
	logRules(input, event, rulesOf(notices), true)
	what := map[string]string{
		"pre-tool-use-bash":  "the command runs; fix what applies afterwards",
		"pre-tool-use-agent": "the launch runs; send the agent what it lacks if it needs it",
	}[event]
	if input.Tool.To != "" {
		what = "the message is sent"
	}
	if what == "" {
		what = "nothing was refused"
	}
	return stamp("notice only, %s:\n- %s", what, joinProblems(notices, "\n- "))
}

// logRules appends one ledger line per distinct rule. A ledger failure goes to the hook log and never changes
// the hook's answer.
func logRules(input agents.Event, event string, rules []rule, notice bool) {
	dir := input.StateDir
	if dir == "" {
		return
	}
	now := time.Now().UTC()
	var ds []hooklog.Denial
	seen := map[rule]bool{}
	for _, r := range rules {
		if !seen[r] {
			seen[r] = true
			ds = append(ds, hooklog.Denial{Time: now, Session: input.SessionID, Event: event, Rule: string(r), AgentType: input.AgentType, Notice: notice})
		}
	}
	if err := hooklog.AppendDenials(dir, ds); err != nil {
		_ = hooklog.Append(dir, now, event, "denial ledger: "+err.Error())
	}
}
