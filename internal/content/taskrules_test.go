package content

import (
	"strings"
	"testing"
)

var taskRules = []string{
	"Never add `.bushi/` to `.gitignore` or commit the task document. One document per feature: reuse it",
	"fix what the check reports before anything else. `base-commit` is the baseline for writers and the verifier, and `test` the suite command under `## Verification`; leave `delivery` empty until the plan is approved.",
	"Store no status, progress or next steps",
	"the user's words verbatim, in their language",
	"Mark a task `[x]` only after observing its outcome and checks, ending its line with `Commit <sha>.`",
	"A task awaiting the user's answer is `[?]`",
	"The Log is append-only: L1 is the request that started the task, verbatim",
	"A requirement change appends its verbatim Log entry, rewrites only the affected S#",
}

func TestTheTaskDocumentRulesAreSentInsteadOfLoaded(t *testing.T) {
	rules, err := TaskDocumentRules()
	if err != nil {
		t.Fatal(err)
	}
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	inText, err := OutputStyle(DefaultThresholds, Features{TaskRulesInText: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range taskRules {
		if !strings.Contains(rules, w) {
			t.Errorf("the sent rules lack %q", w)
		}
		if strings.Contains(style, w) {
			t.Errorf("the start-up text still holds %q", w)
		}
		if !strings.Contains(inText, w) {
			t.Errorf("a runtime whose hooks do not send the rules lacks %q", w)
		}
	}
	pointer := "Bushi sends the rules for keeping the document once it exists, and again after compaction; follow them."
	if !strings.Contains(style, pointer) || strings.Contains(inText, pointer) {
		t.Error("only a runtime whose hooks send the rules says that they arrive")
	}
	for _, s := range []string{style, inText} {
		doc := section(t, s, "### Task document")
		if !strings.Contains(doc, "create the document without asking with `bushi task new <name>") || !strings.Contains(doc, "\n- When you add or change a command, option or message, update its help text and docs in the same task.\n") {
			t.Errorf("the section lost when to create the document or its last rule:\n%s", doc)
		}
	}
}
