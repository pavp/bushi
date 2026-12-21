package claude

import (
	"os"
	"regexp"
	"slices"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/taskdoc"
)

// substackWait is what the gate knows about the finished substack that waits for the user's answer,
// deliver now or later.
type substackWait struct {
	// Substack is the ready substack the gate last saw; zero when none is ready.
	Substack taskdoc.Substack `json:"substack,omitzero"`
	// SubstackMark is the last Log entry number when Substack started waiting; only a later answer entry counts.
	SubstackMark int `json:"substackmark,omitempty"`
	// SubstackAnswered is set once an answer entry quoting a prompt kept for it names Substack.
	SubstackAnswered bool `json:"substackanswered,omitempty"`
	// SubstackPrompts are the user's prompts since Substack started waiting, the only words its answer may
	// quote; kept apart from the plan's prompts so that a plan approval never quotes them.
	SubstackPrompts []string `json:"substackprompts,omitempty"`
	// SubstacksAnswered are the ranges the user has answered, kept across plan changes so a substack that
	// stops and starts being ready again, as when a task is added to it, is not asked twice.
	SubstacksAnswered []taskdoc.Substack `json:"substacksanswered,omitempty"`
}

var substackAnswerEntry = regexp.MustCompile(`(?m)^- L([1-9]\d*) \d{4}-\d{2}-\d{2} approval(?: \[[^\]]*\])?: substack ([1-9]\d*)-([1-9]\d*): "(.*)$`)

// substackWaits returns the substack that finished last and whether it still waits for the user's answer.
func substackWaits(a planApproval) (taskdoc.Substack, bool) {
	return a.Substack, a.Substack != (taskdoc.Substack{}) && !a.SubstackAnswered
}

// settleSubstack brings the wait up to the document: a newly ready substack waits from seen, the last Log
// entry the gate read before; an answer entry after that mark naming its range and quoting a prompt kept
// for it answers it. A range answered once stays answered.
func settleSubstack(w substackWait, seen int, src []byte) substackWait {
	answered := w.SubstacksAnswered
	if w.SubstackAnswered && !slices.Contains(answered, w.Substack) {
		answered = append(answered, w.Substack)
	}
	ready, ok := taskdoc.ReadySubstack(src)
	if !ok {
		return substackWait{SubstacksAnswered: answered}
	}
	if ready != w.Substack {
		w = substackWait{Substack: ready, SubstackMark: seen, SubstackAnswered: slices.Contains(answered, ready)}
	}
	w.SubstacksAnswered = answered
	if w.SubstackAnswered {
		return w
	}
	for _, m := range substackAnswerEntry.FindAllSubmatch(src, -1) {
		if atoiOr0(string(m[1])) > w.SubstackMark && atoiOr0(string(m[2])) == ready.First &&
			atoiOr0(string(m[3])) == ready.Last && quotesIn(string(m[4]), w.SubstackPrompts) {
			// The answered state is kept, so the prompts are no longer needed.
			w.SubstackAnswered, w.SubstackPrompts = true, nil
			w.SubstacksAnswered = append(answered, ready)
			break
		}
	}
	return w
}

// waitingSubstack returns cwd's task document and its finished substack when that waits for the user's answer,
// settling the document as the gate does without saving the state; ok is false when none waits or the plan
// gate is opted out.
func waitingSubstack(cwd, dir string) (doc string, sub taskdoc.Substack, ok bool, err error) {
	file, found := planGateFile(cwd)
	if optedOut(dir, config.OptOutPlanGate) || !found {
		return "", taskdoc.Substack{}, false, nil
	}
	st, err := loadPlanGate(file)
	if err != nil {
		return "", taskdoc.Substack{}, false, err
	}
	doc, _, _ = resolvePlan(cwd, st)
	if doc == "" {
		return "", taskdoc.Substack{}, false, nil
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return "", taskdoc.Substack{}, false, err
	}
	prev, known, _ := planState(st, doc, src)
	if !known {
		return "", taskdoc.Substack{}, false, nil
	}
	a, _ := settle(prev, known, src)
	sub, ok = substackWaits(a)
	return doc, sub, ok, nil
}

func equalWait(x, y substackWait) bool {
	return x.Substack == y.Substack && x.SubstackMark == y.SubstackMark &&
		x.SubstackAnswered == y.SubstackAnswered && slices.Equal(x.SubstackPrompts, y.SubstackPrompts) &&
		slices.Equal(x.SubstacksAnswered, y.SubstacksAnswered)
}
