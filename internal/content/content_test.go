package content

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"
)

// startupBudgetEstimate is the user's 7,500 measured start-up tokens (output style, agent and skill descriptions) divided by 1.27,
// rounded up from the measured/estimated ratios 1.235 (2026-11-27) and 1.264 (2026-11-28, skill listing overhead included).
// Raised by 183 for the bushi-evidence and bushi-pr-description descriptions, provisionally until the start-up
// measurement replaces the instance CLAUDE.md snippet and skill links they move out of (pr-evidence, 2026-12-01).
// Raised by 87 for the trigger line that loads them, provisionally on the same terms (pr-evidence, 2026-12-01).
// Raised by 8 for the line that makes an approved plan's delta wait for the user (plan-gates, 2026-12-02).
// Raised by 83 for the read-only rule's exception that creates an analysis document (analysis-document, 2026-12-02).
// Raised by 123 for the UI reference rule and the line that hands a reference to a writer by path under its own heading (ui-reference-parity, 2026-12-08).
// Raised by 55 for the echo risk declaration that replaces the commit trailer line (risk-declaration-store, 2026-12-10).
// Raised by 20 for staging in its own command before the echo and commit, which agents chained otherwise (risk-declaration-store, 2026-12-10).
// Raised by 5 for the commit form a done task line ends with, after a task line with the commit after its name
// briefly dropped its task from an approved plan (plan-gate-restore-approval, 2026-12-10).
// Raised by 43 for the testing rule that a test fails at its assertion and reaches old code through a
// copy of the base commit, never a stash shared by every worktree (claude3-flow-gaps, 2026-12-11).
// Raised by 9 for the mapping rule that states the explorer's cost instead of a numeric trigger
// (explorer-launch-rule, 2026-12-12).
// Raised by 33 for the rule that sends reviews and consultations, even of a named model, to general-purpose
// instead of the explorer (review-routing, 2026-12-12).
// Raised by 14 for the rule that resumes an explorer stopped at its turn cap only for a named gap (review-routing,
// 2026-12-12).
// Raised by 21 for the rule that a worker's checks count only when run after its last edit on the delivered
// tree, replacing the parent's re-run of one reported command (point-2-verification D2, 2026-12-12).
// Raised by 34 for the bushi-browser-safety description and the user-interface rule that loads it before the first
// browser call, less the slicing clause that told to write budget: exception for a unit over budget (browser-safety, 2026-12-13).
// Raised by 38 for the UI reference rule fixing every difference it can and naming the three kinds that reach the user
// (frontend-design-loop, 2026-12-14).
// Raised by 74 for the bushi-ui description and the lines that load it before the first edit of a user interface
// and hand it to a writer (frontend-design-loop, 2026-12-14).
// Raised by 10 for the bushi-ui description naming the mobile and desktop width check (frontend-design-loop, 2026-12-14).
// Raised by 70 for the plan stop that follows the slice count (one slice shown, two or more asked in plain text)
// and the one-question rule scoped to the agent's own questions (plan-gate-alignment, 2026-12-18).
// Raised by 104 for the writer trigger's two regimes: the parallel trigger in any zone, and a single unit from zone
// high on as a judgment stating the writer's cost (plan-gate-alignment, 2026-12-18).
// Raised by 41 for the memory rule that saves a finding whose fix is blocked and wins over Engram's grouping
// (plan-gate-alignment, 2026-12-18).
// Raised by 7 for the edit-surfaces wording that writes one path per line and a new-file directory as a path entry,
// which the launch guard reads, instead of a prose line it refuses (edit-surfaces-wording, 2026-12-18).
// Raised by 153 for the review trigger and the bushi-review description, which the workflow now launches (auto-review, 2026-12-30).
// Raised by 73 for which fixes are reviewed again, the review before the verifier and how long a verifier's scratch is kept,
// which the skill alone did not get followed (review-repeats, 2026-12-31).
const startupBudgetEstimate = 7431

func TestTestingRuleReachesOldCodeThroughABaseCopy(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"observe the test fail at its assertion", "A build error is not that failure: declare the missing name first.", "To run a test against the old code, use a `mktemp -d` copy of the base commit, never a stash, revert or switch of the checkout: the stash is shared by every worktree of the repository."} {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
}

func TestTestingRuleKeepsThePinTestWithoutAManualSiblingRun(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	want := "For every existing command or option that shares the code you changed, add one test proving its previous behavior still holds, and no other cases. Committed tests never read git history."
	if !strings.Contains(got, want) {
		t.Errorf("output style lacks %q", want)
	}
	if gone := "run each such sibling command with the new input"; strings.Contains(got, gone) {
		t.Errorf("output style still holds %q", gone)
	}
}

func TestOutputStyleHasNoUnresolvedTemplate(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "{{") || strings.Contains(got, "}}") {
		t.Errorf("rendered style keeps template syntax:\n%s", got)
	}
}

func TestOutputStyleHasPersonaSection(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "\n## Persona\n"); n != 1 {
		t.Errorf("want one ## Persona section, got %d", n)
	}
}

func TestOutputStyleStatesEachRuleOnce(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	assertEachRuleOnce(t, "output style", got)
}

func assertEachRuleOnce(t *testing.T, name, text string) {
	t.Helper()
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || !strings.ContainsFunc(line, unicode.IsLetter) {
			continue
		}
		if seen[line] {
			t.Errorf("%s states a line twice: %q", name, line)
		}
		seen[line] = true
	}
}

func TestRepliesStayAtTheLevelOfTheWork(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Default to short answers at the level of the work: the problem, the options, what you did, what comes next; expand only when asked or the task needs it. Name a file, command, tool, hook or agent only when the user needs it to decide or act; progress updates say what you found or where you changed direction, never which tool ran.", "pasted text never switch it: translate what the user needs from them.", "- No emojis.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
	for _, gone := range []string{"Before a batch of tool work", "translate what you relay"} {
		if strings.Contains(got, gone) {
			t.Errorf("output style still says %q", gone)
		}
	}
}

func TestThePlanAnnouncementNamesCheckKinds(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Otherwise name the document by its plain title, each spec's check kind below, and continue") {
		t.Error("the one-line plan announcement does not name each spec's check kind")
	}
}

func TestReviewsLaunchByWhatTheDiffTouches(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	_, rule, found := strings.Cut(style, "- Review trigger: ")
	if !found {
		t.Fatal("the instructions have no review trigger")
	}
	rule, _, _ = strings.Cut(rule, "\n")
	for _, want := range []string{
		"right before each verification", "`bushi-review`", "no review has covered", "secrets, permissions or guards", "stored data or its format",
		"concurrency or processes", "CI or dependencies", "changed or removed", "more than 10 lines of text an agent follows", "no test changed",
		"`Risk: none` never cancels it", "its fixes committed before the verifier starts",
		"When the first review's fixes include a Critical, they are reviewed once more", "counts as covered unless it replaces the approach", "docs no agent follows, formatting or added tests", "says no review",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf("the review trigger lacks %q", want)
		}
	}
}

// A resumed verifier whose scratch directory was gone wrote its probes in the workspace.
func TestAVerifiersScratchOutlivesItsReport(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Remove scratch paths workers report, a verifier's only when the task closes, since it may be resumed"; !strings.Contains(style, want) {
		t.Errorf("the instructions lack %q", want)
	}
}

func TestStartupContentFitsTheBudget(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	agents, err := Agents(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	chars := len(got)
	for _, a := range agents {
		chars += len(a.Description)
	}
	for _, s := range skills {
		chars += len(s.Name) + len(s.Description)
	}
	t.Logf("start-up content: about %d estimated tokens", chars/4)
	if tokens := chars / 4; tokens > startupBudgetEstimate {
		t.Errorf("start-up content is about %d estimated tokens, budget %d", tokens, startupBudgetEstimate)
	}
}

func TestDelegationPassesAUIReferenceByPath(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"A UI reference reaches a writer only as a file path", "the path shown beside it", "stays inline, whatever the writer trigger says"} {
		if !strings.Contains(style, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
	guidance := section(t, style, "### Code and conduct")
	if !strings.Contains(guidance, "only the user accepts one") {
		t.Error("the UI reference rule must leave accepting a difference to the user")
	}
	for _, want := range []string{"fix every difference you can and compare again", "report only what remains: what you cannot fix and why, what conflicts with the project's design system, or what the reference leaves ambiguous"} {
		if !strings.Contains(guidance, want) {
			t.Errorf("the UI reference rule lacks %q", want)
		}
	}
	if writer := agentByName(t, "bushi-writer").Body; !strings.Contains(writer, "`## "+Sections.UIReference+"` section") {
		t.Errorf("the writer body must name the %q section", Sections.UIReference)
	} else if !strings.Contains(writer, "each remaining difference from the reference") {
		t.Error("the writer report must list each remaining difference from the reference")
	} else if !strings.Contains(writer, "fix every difference you can and compare again; return only what remains") {
		t.Error("the writer must fix what it can before returning the remaining differences")
	} else if !strings.Contains(writer, "with why it stays: you cannot fix it, it conflicts with the project's design system, or the reference leaves it ambiguous") {
		t.Error("the writer report must say why each remaining difference stays")
	}
}

func TestReadOnlyRuleNamesTheAnalysisException(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	_, rule, _ := strings.Cut(got, "- Establish change authorization first.")
	rule, _, _ = strings.Cut(rule, "\n")
	for _, want := range []string{"Exception: when the user asks for an analysis, or for a second report on a question you already reported on, run `bushi analysis new <name>` without asking and say in one line that the analysis document exists; never for a first report or a one-turn question.", "That document is the only write allowed: it never authorizes a task document, a branch or source edits."} {
		if !strings.Contains(rule, want) {
			t.Errorf("the read-only rule lacks %q", want)
		}
	}
}

func TestNoAnalysisSkillShipsYet(t *testing.T) {
	if _, err := os.Stat(filepath.Join("skills", "bushi-analysis")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("skills/bushi-analysis exists (err %v); the analysis format lives in the bushi analysis new scaffold", err)
	}
}

func TestRenderersShareTheirTemplateData(t *testing.T) {
	data := newTemplateData(DefaultThresholds, Vocabulary{})
	if data.Sections != Sections || data.SubstackSlices != SubstackSlices || data.ImageWidths != ImageWidths || data.Vocab != claudeCode {
		t.Errorf("newTemplateData = %+v, want Sections, SubstackSlices, ImageWidths and Vocab filled", data)
	}
	out, err := renderText("t", "{{.ImageWidths.Pair}} {{.SubstackSlices}} {{.Sections.Verification}} {{.Vocab.Shell}}", DefaultThresholds, Vocabulary{})
	if err != nil || out != "400 5 Verification Bash" {
		t.Errorf("renderText = %q, %v, want the shared fields rendered", out, err)
	}
}

func TestTemplatesHaveNoThresholdLiterals(t *testing.T) {
	values := []int{
		DefaultThresholds.InvestigationCalls,
		DefaultThresholds.InvestigationTokensK,
		DefaultThresholds.SequentialLookups,
		DefaultThresholds.ExplorerHandoffTokensK,
		DefaultThresholds.InlineWriteFloorLines,
		DefaultThresholds.ReviewTextLines,
		DefaultThresholds.SliceBudget,
		DefaultThresholds.ContextBackstopTokensK,
	}
	for _, fsys := range []fs.FS{templates, skillFiles} {
		assertNoThresholdLiterals(t, fsys, values)
	}
}

func assertNoThresholdLiterals(t *testing.T, fsys fs.FS, values []int) {
	t.Helper()
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		for _, v := range values {
			// Small values only count with a unit, so numbered lists such as "item 3" stay legal.
			pattern := `(^|[^0-9A-Za-z])%d(K|\+| calls| lookups| tokens| changed lines| lines)`
			if v >= 10 {
				pattern = `(^|[^0-9A-Za-z])%d([^0-9]|$)`
			}
			literal := regexp.MustCompile(fmt.Sprintf(pattern, v))
			if literal.Match(body) {
				t.Errorf("%s hardcodes threshold %d; render it from Thresholds", path, v)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRenderRejectsUnknownData(t *testing.T) {
	fsys := fstest.MapFS{"templates/x.md.tmpl": {Data: []byte("{{.Thresholds.Missing}}")}}
	if _, err := renderFS(fsys, "x.md.tmpl", DefaultThresholds, Features{}); err == nil {
		t.Error("want an error for an unknown threshold")
	}
}

func TestOutputStyleTeachesTheTranslatedRiskLine(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{"in the user's language", "`Risk: security [R2], delivery [R5] (reason)`", "Riesgo", "Risque", "R1 irreversible data", "R6 untested", "Before writing none, check whether the diff changes code", "Write it only in the reply that delivers new or changed code, or when the risk changes", "never in progress updates, answers, CI or verifier results, PRs, merges or releases"}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
	// The commit mechanics live in bushi-work-unit-commits alone.
	for _, mechanic := range []string{"plain echo", "heredocs", "own Bash command", "git commit -m", "Risk line in the commit message"} {
		if strings.Contains(got, mechanic) {
			t.Errorf("output style still carries the commit mechanic %q", mechanic)
		}
	}
}

func TestOutputStyleRoutesToBushiAgentsWithLaunchSections(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{"bushi-explorer", "bushi-writer", "bushi-verifier", "Risk: none"}
	for _, s := range []string{Sections.SkillsToLoad, Sections.EditSurfaces, Sections.Verification, Sections.KnownFailures, Sections.UIReference} {
		wants = append(wants, "`## "+s+"`")
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
}

func TestOutputStyleListsEveryHighRiskItem(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for i, item := range HighRiskItems {
		if item.Number != i+1 {
			t.Errorf("item %d is numbered %d", i+1, item.Number)
		}
		if line := fmt.Sprintf("  %d. %s\n", item.Number, item.Text); !strings.Contains(got, line) {
			t.Errorf("risk list lacks %q", line)
		}
	}
	for _, item := range []string{"1. data or irreversible effects", "2. security", "3. contracts others consume", "4. concurrency", "5. delivery or environment", "6. no test would catch"} {
		if !strings.Contains(got, item) {
			t.Errorf("risk list lacks %q", item)
		}
	}
}

func TestTaskFrontmatterGrammarIsPinned(t *testing.T) {
	var got []string
	for _, f := range TaskFrontmatter {
		got = append(got, f.Key)
	}
	want := []string{"task", "branch", "base", "base-commit", "test", "created", "budget", "budget-source", "forecast", "delivery", "publish", "substacks", "slices"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("task frontmatter keys = %v, want %v", got, want)
	}
}

func TestOutputStyleTimesTheVerifierByRisk(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Run it at the close of a slice naming item 1 or 2; other high-risk deliveries share one, before the evidence pass or when the hook asks"; !strings.Contains(got, want) {
		t.Errorf("output style lacks %q", want)
	}
}

func TestTheParentCompletesAVerifierWithoutRelaunchingIt(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"any whole-suite pass on that commit with a clean tree",
		"run the commands it reports unverified and resume it with their output",
		"Info findings relaunch it only when their fix names a high-risk item: reread a wording fix; fix a small defect test-first, or log it",
	} {
		if !strings.Contains(style, want) {
			t.Errorf("style lacks %q", want)
		}
	}
}

func TestCorrectionsContinueWhileThereIsProgress(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"one correction batch fixing them all, then one recheck of only those",
		"Repeat while a round closes a blocker or tries a new cause, from the second on fixing every case of its kind",
		"After three blocked verdicts in a row, rethink the cause and prefer the simpler design instead of patching, without asking",
		"Ask the user, as one decision, only when the fix changes scope or accepts a limit, nothing new is left, or six in a row blocked",
	} {
		if !strings.Contains(style, want) {
			t.Errorf("style lacks %q", want)
		}
	}
	if strings.Contains(style, "earns a second batch") {
		t.Error("style still caps corrections at a second batch for the same blocker")
	}
}

func TestOutputStyleTrustsAWorkersRunOnTheTreeItLeft(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"A worker's checks count only when run after its last edit on the tree you deliver; otherwise run the project's checks once yourself.", "run the project's checks once on the combined tree"} {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
	for _, gone := range []string{"re-run one command a worker reported", "run one seam check (the full suite, once)"} {
		if strings.Contains(got, gone) {
			t.Errorf("output style still holds %q", gone)
		}
	}
}

func TestOutputStyleTeachesTheTaskDocument(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{".bushi/tasks/<name>.md", "bushi task new <name>", "when that call is denied", "Bushi sends the rules for keeping the document", "Never push"}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
}

func TestTaskDocumentArchivesAtTheMergeReportWithoutAsking(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"run `bushi task archive <name> --yes` without asking and say in one line that the task was archived", "if it refuses, leave the document and ask nothing", "`--dropped` only when the user says it is abandoned"} {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
}

func section(t *testing.T, text, heading string) string {
	t.Helper()
	start := strings.Index(text, "\n"+heading+"\n")
	if start < 0 {
		t.Fatalf("no %q section", heading)
	}
	rest := text[start+len(heading)+2:]
	if end := strings.Index(rest, "\n### "); end >= 0 {
		rest = rest[:end]
	}
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func TestBuiltInGuidanceSharesCodeRulesWithWriterAndStaysSmall(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	guidance := section(t, style, "### Code and conduct")
	if tokens := len(guidance) / 4; tokens > 500 {
		t.Errorf("built-in guidance is about %d tokens, ceiling 500", tokens)
	}
	writer := agentByName(t, "bushi-writer").Body
	for _, rule := range []string{"Write the minimal code the task needs", "Comment only a non-obvious why", "Never introduce injection-class vulnerabilities", "compare the result with it side by side"} {
		if !strings.Contains(guidance, rule) || !strings.Contains(writer, rule) {
			t.Errorf("rule %q must be in both the guidance and the writer body", rule)
		}
	}
}

func TestSlicingRulesRenderTheBudgetAndTheFallback(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	slicing := section(t, style, "### Delivery and slicing")
	for _, want := range []string{fmt.Sprint(DefaultThresholds.SliceBudget), "bushi-slice-plan", "bushi-work-unit-commits", "bushi-slice-diff", "size hook reports", "itemized forecast", "build", "ceiling"} {
		if !strings.Contains(slicing, want) {
			t.Errorf("slicing section lacks %q", want)
		}
	}
}

func TestTaskDocumentKeepsThePlanWhetherOrNotTheSkillLoads(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	taskdoc := section(t, style, "### Task document")
	skill, doc := strings.Index(taskdoc, "call the Skill tool with `bushi-slice-plan`"), strings.Index(taskdoc, "bushi task new <name>")
	if skill < 0 || doc < skill || strings.Contains(taskdoc, "`slices` empty when unknown") {
		t.Error("task document section must call bushi-slice-plan, then create the document")
	}
	slicing := section(t, style, "### Delivery and slicing")
	for _, want := range []string{"Whether or not a skill loaded", "`budget`, `budget-source`, `forecast` and `slices`"} {
		if !strings.Contains(slicing, want) {
			t.Errorf("slicing section lacks %q", want)
		}
	}
	// The commit hook and bushi-work-unit-commits mark only the overrun slice's row; a document-wide
	// budget: exception would lift every slice.
	if strings.Contains(slicing, "budget: exception") {
		t.Error("slicing section must not tell to write budget: exception for a unit over budget")
	}
}

func TestOverBudgetPlanStopsEvenWhenTheWholeChangeWasAsked(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	taskdoc := section(t, style, "### Task document")
	if !strings.Contains(taskdoc, "end the turn there and wait; the build is not authorized until the user answers") {
		t.Error("the task document section lost the over-budget stop")
	}
	if !strings.Contains(style, "A request for the whole change at once never authorizes building a large task over the slice budget") {
		t.Error("routing must say a request for the whole change does not lift the over-budget stop")
	}
}

func TestOutputStyleLoadsTheEvidenceSkillsBeforeDoneAndThePR(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	delivery := section(t, style, "### Delivery and slicing")
	evidence := strings.Index(delivery, "Before you call a change done, close a slice, report a review round addressed or open a pull request, call the Skill tool with `bushi-evidence`, even with tests green")
	description := strings.Index(delivery, "Then, before you open a pull request or write or update its description, call it with `bushi-pr-description`.")
	if evidence < 0 || description < evidence {
		t.Error("delivery section must call bushi-evidence before done or a PR, then bushi-pr-description before a PR or its description")
	}
}

func TestMultiUnitTaskOverBudgetIsLarge(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("two or more units whose estimated total exceeds the slice budget of %d changed lines", DefaultThresholds.SliceBudget)
	if !strings.Contains(style, want) {
		t.Errorf("output style lacks %q", want)
	}
}

func TestSlicesUseTheOneLineForm(t *testing.T) {
	for _, f := range TaskFrontmatter {
		if f.Key == "slices" && (!strings.Contains(f.Value, "- <number> <name> <tasks, comma-separated> <start sha>") || !strings.Contains(f.Value, "without the start sha until the slice starts")) {
			t.Errorf("slices value = %q", f.Value)
		}
	}
}

func TestRemoteRuleStaysInThePromptWithoutTheSuppressedPromptClaim(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(style, "Permission to develop locally does not authorize remote work") {
		t.Error("output style lost the remote-operation rule")
	}
	if strings.Contains(strings.ToLower(style), "suppress") {
		t.Error("output style claims that some mode suppresses prompts; explicit ask rules prompt in every mode")
	}
}

const (
	styleDocsLine  = "Before coding against a library API not already used in this repo, look up its docs with context7; queries name public libraries only."
	writerDocsLine = "Before writing code against a library API you have not already seen used in this repo, or when a library error or version change is the problem, look up its docs with context7 (resolve the id once, then one specific query); skip it when the repo already shows the usage. Queries name public libraries only: no proprietary code, internal identifiers, or secrets."
)

func TestDocsLookupGuidanceFollowsTheOptOut(t *testing.T) {
	tests := []struct {
		name string
		f    Features
		want bool
	}{
		{"installed by default", Features{}, true},
		{"omitted when opted out", Features{NoDocsLookup: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			style, err := OutputStyle(DefaultThresholds, tt.f)
			if err != nil {
				t.Fatal(err)
			}
			agents, err := Agents(DefaultThresholds, tt.f)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(section(t, style, "### Code and conduct"), styleDocsLine); got != tt.want {
				t.Errorf("style has the short line = %v, want %v", got, tt.want)
			}
			if strings.Contains(style, "resolve the id once") {
				t.Error("the full line belongs only to the writer body")
			}
			for _, a := range agents {
				has := strings.Contains(a.Body, writerDocsLine)
				if want := tt.want && a.Name == "bushi-writer"; has != want {
					t.Errorf("%s has the full line = %v, want %v", a.Name, has, want)
				}
				if a.Access == AccessRead && strings.Contains(a.Body, "context7") {
					t.Errorf("%s has no MCP tools, yet mentions context7", a.Name)
				}
			}
		})
	}
}

func TestEveryBulletStartsItsOwnLine(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	agents, err := Agents(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"output style": style}
	for _, a := range agents {
		texts[a.Name] = a.Body
	}
	for name, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, ".- ") {
				t.Errorf("%s: a bullet is joined to the previous one: %q", name, line)
			}
		}
	}
}

func TestInstructionsTeachNoMilestoneCodes(t *testing.T) {
	code := regexp.MustCompile(`\bM([0-9]{1,2}|[A-E])\b`)
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"output style": style}
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range skills {
		texts[s.Name] = skillText(s)
	}
	for name, text := range texts {
		text = strings.ReplaceAll(text, "Never put codes (M1, MB)", "")
		if m := code.FindString(text); m != "" {
			t.Errorf("%s names the milestone code %q; name milestones by their plain title", name, m)
		}
	}
}

func TestWriterPromptListsNewFileDirectoriesAsPathEntries(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	delegation := section(t, got, "### Delegation prompt")
	want := "(exact repository-relative paths or narrow globs, one per line, notes in parentheses, untracked targets included; a directory such as `pkg/` allows new files under it)"
	if !strings.Contains(delegation, want) {
		t.Errorf("delegation prompt lacks %q", want)
	}
	if strings.Contains(delegation, "the directories where new files are allowed") {
		t.Error("delegation prompt still asks for new-file directories without saying how to write them")
	}
}

func TestRoutingMapsByJudgmentNotTrigger(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	routing := section(t, got, "### Routing")
	for _, want := range []string{
		"- Inline lookups use parallel batches of bounded searches and line ranges, not whole large files.",
		"- Mapping is a judgment, not a trigger. A `bushi-explorer` starts from an empty context and costs about as much as a small task: launch one only when the answer means sweeping many files or directories and you need the conclusion, not the contents. Spot-check one item of its handoff without rereading the mapped evidence, then size the task again.",
		"A trigger below is mandatory when its condition holds, so check it; when the check leaves a doubt, work inline. When the delegated step resolves, size the task again.",
	} {
		if !strings.Contains(routing, want) {
			t.Errorf("routing lacks %q", want)
		}
	}
	for _, gone := range []string{"Inline evidence budget", "Mapping trigger", "sequential lookups", "routing defect"} {
		if strings.Contains(routing, gone) {
			t.Errorf("routing still has %q", gone)
		}
	}
}

// Reviews asked of a named model went to bushi-explorer with a model override, which maps code instead of judging it.
func TestReviewsGoToAGeneralAgentNotTheExplorer(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(style, "Reviews and consultations, even of a named model, go to `general-purpose` with that model, told to edit nothing.") {
		t.Error("output style does not route reviews to general-purpose")
	}
	if !strings.Contains(style, "Resume a partial explorer handoff only for a named gap.") {
		t.Error("output style does not say when to resume a capped explorer")
	}
	agents, err := Agents(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		if a.Name == "bushi-explorer" && !strings.HasSuffix(a.Description, "; never for reviews.") {
			t.Errorf("explorer description %q does not rule out reviews", a.Description)
		}
	}
}

// Before writing, both the main agent and the writer look up where the project keeps each kind,
// from written rules before siblings.
func TestCodeRulesLookUpPlacementBeforeAddingAFile(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	guidance := section(t, style, "### Code and conduct")
	writer := agentByName(t, "bushi-writer").Body
	for _, w := range []string{"Before adding a file or a top-level declaration (constant, type, schema, helper)", "the task document's `### Placement` lines", "what the project wrote about it (opened)", "what its tooling enforces", "what most files of that kind do, never one sibling", "when nothing decides, ask once"} {
		if !strings.Contains(guidance, w) || !strings.Contains(writer, w) {
			t.Errorf("%q must be in both the guidance and the writer body", w)
		}
	}
}

// A user's correction about placement becomes a rule for the rest of the task, never a one-off fix.
func TestUserPlacementCorrectionBecomesARule(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	guidance := section(t, style, "### Code and conduct")
	for _, w := range []string{"When the user corrects a placement, name or structure", "state the general rule", "fix every other place in the change that breaks it", "keep it for the task", "a `### Placement` line with source `user`", "never propose editing the project's conventions document"} {
		if !strings.Contains(guidance, w) {
			t.Errorf("guidance lacks %q", w)
		}
	}
}
