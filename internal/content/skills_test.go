package content

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func skillByName(t *testing.T, skills []Skill, name string) Skill {
	t.Helper()
	for _, s := range skills {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no skill %q", name)
	return Skill{}
}

func skillText(s Skill) string {
	var b strings.Builder
	for _, f := range s.Files {
		b.WriteString(f.Content)
	}
	return b.String()
}

func TestSkillsAreBushiPrefixedAndModelInvocable(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range skills {
		entry := s.Files[len(s.Files)-1]
		if entry.Path != "SKILL.md" {
			t.Errorf("%s: last file = %s, want SKILL.md", s.Name, entry.Path)
		}
		name, err := frontmatterValue(entry.Content, "name")
		if err != nil || name != s.Name || !strings.HasPrefix(name, "bushi-") {
			t.Errorf("%s: frontmatter name = %q (%v), want the bushi- directory name", s.Name, name, err)
		}
		if s.Description == "" || strings.Contains(s.Description, "\n") {
			t.Errorf("%s: description must be one non-empty line, got %q", s.Name, s.Description)
		}
		if strings.Contains(entry.Content, "\ndisable-model-invocation: true\n") {
			t.Errorf("%s: disable-model-invocation is set, so the workflow cannot launch it", s.Name)
		}
		if strings.Contains(skillText(s), "{{") || strings.Contains(skillText(s), "}}") {
			t.Errorf("%s keeps template syntax", s.Name)
		}
	}
}

// notSkillNames are backticked kebab-case words in the skills that name no skill; task-document keys are added in the test.
var notSkillNames = map[string]bool{"linguist-generated": true, "linguist-documentation": true, "cherry-pick": true, "side-by-side": true,
	"data-loss": true, "wrong-result": true, "behavior-activated": true, "pre-existing": true}

func TestSkillsReferenceOnlyBushiSkills(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	notSkill := map[string]bool{}
	for k := range notSkillNames {
		notSkill[k] = true
	}
	for _, f := range TaskFrontmatter {
		notSkill[f.Key] = true
	}
	kebab := `([a-z][a-z0-9]*(?:-[a-z0-9]+)+)`
	refs := []*regexp.Regexp{regexp.MustCompile("`" + kebab + "`"), regexp.MustCompile(`→ \*{0,2}` + kebab)}
	for _, s := range skills {
		for _, f := range s.Files {
			for _, re := range refs {
				for _, m := range re.FindAllStringSubmatch(f.Content, -1) {
					if !strings.HasPrefix(m[1], "bushi-") && !notSkill[m[1]] {
						t.Errorf("%s/%s references %q, which is not a bushi- skill", s.Name, f.Path, m[1])
					}
				}
			}
		}
	}
}

func TestSkillsRenderTheSliceBudget(t *testing.T) {
	th := DefaultThresholds
	th.SliceBudget = 777
	skills, err := Skills(th)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"bushi-slice-plan", "bushi-slice-diff", "bushi-work-unit-commits"} {
		text := skillText(skillByName(t, skills, s))
		if !strings.Contains(text, "default **777") || strings.Contains(text, fmt.Sprint(DefaultThresholds.SliceBudget)) {
			t.Errorf("%s does not render the configured slice budget", s)
		}
	}
}

// TestSkillsKeepTheUpstreamInvariants pins the passages that must not diverge from the upstream skills.
func TestSkillsKeepTheUpstreamInvariants(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	budget := fmt.Sprint(DefaultThresholds.SliceBudget)
	anchors := map[string][]string{
		"bushi-slice-plan": {
			"The forecast must be itemized: every file or area to touch, its own estimated `additions + deletions` as a low–high range, and a one-line basis",
			"Gate on the high end of a range, never the average — for the total and for each slice alike. Over budget means **strictly above** the active number; landing exactly on it passes.",
			"The review budget defaults to **" + budget + " changed lines** (binaries and generated files excluded — lockfiles, snapshots, codegen output; forecast them as their own item, outside the total)",
			"Each slice is one deliverable work unit that builds and passes tests on its own",
			"- Under it, `At once:`, the slices or tasks independent of each other, or why none.",
			"- Fill each task's `Route` from `At once:`, never an example: tasks it names together on disjoint surfaces, each about 100+ changed lines, are `Route: delegated`; a shared spec or `Stacked` delivery does not make them dependent; the rest are `Route: inline`. Across slices, use worktrees.",
			"Label the two options literally `Stacked` and `Chain`",
		},
		"bushi-slice-diff": {
			"Never coerce `-` to 0: exclude those rows from the `additions + deletions` sum",
			"Decide \"generated\" by path only, never by guessing from content",
			"Keep each PR one deliverable work unit that builds independently",
			"Label the two options literally `Stacked` and `Chain`",
			"Never shrink a diff to fit the budget: no dropped tests, comments or blank lines, and no artificial splits.",
		},
	}
	for name, want := range anchors {
		text := skillText(skillByName(t, skills, name))
		for _, a := range want {
			if !strings.Contains(text, a) {
				t.Errorf("%s lost the passage %q", name, a)
			}
		}
	}
}

// The never-shrink rule lives in the slicing guidance, bushi-slice-diff and bushi-work-unit-commits; bushi-slice-plan does not repeat it.
func TestSlicePlanLeavesTheNeverShrinkRuleToItsCopies(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	plan := skillText(skillByName(t, skills, "bushi-slice-plan"))
	for _, gone := range []string{"Never shrink a diff", "exact-count gate"} {
		if strings.Contains(plan, gone) {
			t.Errorf("bushi-slice-plan still repeats %q", gone)
		}
	}
	if !strings.Contains(plan, "The last slice closes the task.") {
		t.Error("bushi-slice-plan lost \"The last slice closes the task.\"")
	}
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(section(t, style, "### Delivery and slicing"), "The budget is a ceiling, never an exact-count gate; never shrink a diff to fit it.") {
		t.Error("slicing guidance lost the never-shrink rule")
	}
}

func TestSlicingSkillsRecordTheTaskDocument(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	var slices string
	for _, f := range TaskFrontmatter {
		if f.Key == "slices" {
			slices = f.Value[strings.Index(f.Value, "\"")+1 : strings.LastIndex(f.Value, "\"")]
		}
	}
	for name, want := range map[string][]string{
		"bushi-slice-plan":        {"## Bushi task documents", slices, "budget: exception", "`delivery`", fmt.Sprintf("A slice plan of more than %d slices must carry one substack line", SubstackSlices), "the count only raises the question, it never places or sizes a cut", "where a part of the work is complete", "its Risk line", "Complete code that nothing calls yet may land", "word for word", "`one landing`", "`substacks`", "`.bushi/roadmaps/<name>.md`", "its analysis `.bushi/analysis/<base>.md` (extras in `.bushi/analysis/<base>/`)", "re-forecast", "Substacks: after slice <n>", "Substacks: one landing", "the next substack continues on the same tracker", "set `base-commit` to the base's new tip", "Delivery is decided with the plan", "nothing is built until the user approves the plan.", "or the recommended strategy when they name none", "empty means `substack` when `substacks` lists cuts and `end` otherwise", "offer that substack's PRs in one line", "What the user asks to add to an approved plan is approved by that request", "tell them the delta", "Growth you propose yourself waits for their yes", "one kebab-case name of 2-3 words", "Never put codes (M1, MB)", "spec and task ids (S1, T2) stay in the plan's tables", "(the Output Contract's `<change>`)", "A single unit never stopped for approval has no approved plan", "A roadmap's own file takes a base name", "What new thing must the user read, answer or learn, and at which existing stop?", "at most one new question per milestone", "every refusal names its next step", "Tag each spec with its check kind", "`- S3 [same]: ...`", "never lower it without the user", "the slice that completes it", "`  Reference: <path or URL>`", "`### Reference checklist`", "differences are measured against it", "ask once, at that stop, whether one exists", "Ask which wins only when"},
		"bushi-slice-diff":        {"## Bushi task documents", "budget: exception", "plan only", "`delivery`", "ask it only when `delivery` is empty", "each spec keeps its check kind", fmt.Sprintf("a re-cut of more than %d slices also answers `substacks`", SubstackSlices)},
		"bushi-work-unit-commits": {"Branch first", "Conventional Commit", "git diff --numstat -M --cached", "budget: exception", "its own commit", "when tracked work starts", "commit hook", "Never weaken or delete an existing assertion", "Never use credentials found in the repository or `.env`", "never a skill, agent, model or workflow", "Before closing with `Risk: none`", "that is item 3", "A commit needs no risk declaration", "the message carries no Risk line", "Stage and commit in one Bash command if you like, but run `git push` as its own command", "take it out with the soft reset it gives before anything is pushed"},
	} {
		text := skillText(skillByName(t, skills, name))
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
	}
}

func TestSlicePlanStopsForTheSubstackAnswer(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-slice-plan"))
	for _, w := range []string{
		"offer that substack's PRs in one line, asking whether to deliver it now or later, and stop for the answer: nothing of the next substack is built until the user replies.",
		"Record the reply word for word as `- L<n> <date> approval: substack <first>-<last>: \"<reply>\"` and open the PRs only on the user's yes;",
		"Under Chain, slice 1 bases on the tracker and each later slice on the previous slice's branch; the first slice of each later substack bases on the tracker after it moves to the base's new tip.",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-slice-plan lacks %q", w)
		}
	}
}

// TestSlicePlanForecastsTestsApartFromSource pins the two-range forecast and the quartile arithmetic
// on the ratio line that bushi task new and bushi task status print.
func TestSlicePlanForecastsTestsApartFromSource(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-slice-plan"))
	for name, w := range map[string]string{
		"two ranges":        "In a Bushi task, forecast each item that changes behaviour as two ranges, source and tests",
		"ratio line":        "the ratio line `bushi task new` and `bushi task status` print (`Forecast tests at <q1>-<q3> times the source lines`)",
		"quartile rule":     "the test range runs from the source low times the first quartile to the source high times the third quartile",
		"own ratio":         "A refactor or deletion item states its own test ratio and the basis for it",
		"unmeasured":        "When the line says the ratio is not measured, use the fallback ratio it gives and mark the item `unmeasured`",
		"forecast on a row": "Write each slice's forecast on its row as `<low>-<high>`, the sum of its items' source, test and docs ranges",
		"docs range":        "An item that changes passive docs (paths marked `linguist-documentation` in `.gitattributes`, such as a guide or a README) also takes a docs range with its own basis, never multiplied by the ratio",
		"docs stay source":  "Help text, skills and prompts are behaviour: they stay in the source range",
		"docs pointer":      "plus a docs range for an item that changes passive docs",
		"table pointers":    "a source range and a test range for an item that changes behaviour",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-slice-plan lacks the %s rule %q", name, w)
		}
	}
	for _, gone := range []string{"over its forecast", "by that factor"} {
		if strings.Contains(text, gone) {
			t.Errorf("bushi-slice-plan still re-forecasts by an overrun factor: it holds %q", gone)
		}
	}
	if strings.Contains(text, "bushi forecast") {
		t.Error("bushi-slice-plan names a command to run for the forecast; it must name the printed line")
	}
}

func TestEvidenceSkillChecksEachCriterionByItsKind(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	s := skillByName(t, skills, "bushi-evidence")
	for path, want := range map[string][]string{
		"SKILL.md":                    {"saved on both sides with `bushi capture run --out <saved> -- <command>`", "never with a shell redirect, which loses its colors and exit code", "Redact it before drawing.", "Save one file per request or command and side, holding only its output: never write the command into it, never cut it out of a larger file.", "An HTTP response takes `--request` for `--command`", "use the alt text each prints, unchanged", "Run `bushi capture check pr-block.md` there", "Every alt text of a pair names its side", "Each criterion is checked by its kind", "Only a `walk` is blind", "`references/walking.md`", "A verifier's corrections come first", "When a commit since the last passing verifier verdict names a high-risk item, launch `bushi-verifier` on those commits first, before step 1", "`bushi risk --unverified` prints its baseline and those commits; when it prints `no unverified high-risk commits`, go to step 1; its prompt per the routing rules", "Uncommitted work is never the verifier's and does not wait for it", "A report without `Verdict: pass` ends this pass with no record", "once the same verifier, resumed on the fix with its first baseline, returns `Verdict: pass`", "only a verifier report without `Verdict: pass` ends the pass before step 1", "Verification adds nothing to the repository", "The commit stays in the record", "never lower one without the user", "### <the criterion, stated as a fact>", "`Input:`, `Conditions:`, `Count:` or `Identical output:`", "Identical output: <n> of <n>", "a code block above the media", "reports `side-by-side`", "never inside an image", "becomes a pair of images", "`bushi capture term --out", "`bushi capture diff --out", "Evidence in #<N>.", "runs twice, or the block says it was tried once", "`go test ./... passes`", "never who ran a check or which tool did", "one plain line for the overall result", "one Log line per escape", "Checks: S1 test asserted", "without new code, no Risk line.", "`bushi-pr-description`", "`$(git rev-parse --git-common-dir)/bushi/evidence/", "`scripts/same-compare.sh`", "`references/same.md`", "`references/capture-web.md`", "`references/media-by-type.md`", "`walk`: a card when a fresh run walked it", "the lines of one session's answer that show the behavior, verbatim and redacted", "A banned word is allowed only quoted exactly as the user sees or types it", "Evidence in a later pull request that builds on this one, not open yet.", "No project-internal metric", "never estimated", "a test that backs a `walk` or `demo` criterion stay in `evidence.md`, never in the block", "and nothing else", "With no card, the block holds only `No images or video for this change.`", "a rule that a request, a command or a job run reaches → `demo`", "stays in `evidence.md` with its reason, out of the block and the reply", "only when the change is to the assistant itself, takes `--file <saved> --session <request>` in `term`", "`| Reference | Before | After |`", "the reference framed as `<name>-reference.png`", "`### Reference checklist`", "as agreed.", "not accepted yet.", "goes back to whoever builds, who fixes what it can", "the reply lists only what stays: what cannot be fixed and why, what conflicts with the project's design system, or what the reference leaves ambiguous", "asks whether to accept it", "append their reply word for word first", "the result rests on the checklist alone", "from the reference alone and before you look at the result", "or with no task document whose ask gave a reference", "For text an agent follows, after the walker returns save the lines of one session's answer", "never the Bushi verifier, explorer or writer", "a file moved whole with only its import paths changed", "at most 3 edge-case probes", "their findings are exploratory and never change a result", "Load before a change is called done, a PR is opened for it, or what a review asked for is pushed", "when it prints `no unverified high-risk commits`, go to step 1", "a test suite the ask delivers (see `references/media-by-type.md`)", "a delivered suite must fail on a scratch copy with it broken", "ask first, except a delivered e2e suite on its own app"},
		"references/capture-web.md":   {"# Capturing web screens", "`viewports`", "`<flow>/<screen>.layout.txt`", "`<screen>-<width>.png`", "never fails a capture", "clipped by `overflow: hidden`", "`<name>-before.png`", "`<name>-after.png`", "`demo/base`", "present on both sides, never the text that changes", "on the branch side only", "bushi capture web --out <evidence folder>/<name>-before.png", "3 for three locales or a reference with its before and after", "with `--path Reference`", "It prints no alt text", "`| Before | After |` table", "for a `same` criterion only", "`<name>-reference.png`", "it is checked by its checklist"},
		"references/media-by-type.md": {"`bushi capture run`, which saves an output with its colors and exit code", "| CLI |", "| API |", "`bushi capture diff --request \"<method> <path>\"`", "`--header <name>` for each response header the change affects, no other", "goes as a code block above the media", "take `--as` twice", "read the image for any other secret", "never blur or cover a secret on an image yourself", "| Hooks |", "| Logs |", "| Infra |", "| Release |", "| Refactor |", "| Dependency upgrade |", "| Web |", "each screen framed with `bushi capture web`", "screens framed with `--per-row 3`", "never a test runner's", "`bushi capture diff`", "`references/capture-web.md`", "plan only, not applied", "A security fix", "cannot be redacted", "Non-deterministic output", "Huge output", "never shown", "empty boxes", "| Skill or agent text |", "`bushi capture diff --session <the request>`", "with a reference, the reference first", "| Internal rule that no request, command or job run reaches |", "| Job or queue |", "| Migration |", "| Permissions |", "| Library |", "| Performance |", "a disposable database", "No images or video for this change.", "A saved file holds only the output", "Never cut a response out of a larger file", "| Test suite the ask delivers |", "## A suite the ask delivers", "Run it once, with the runner's retries off", "never with `-- <command>`", "when that script starts the app it tests", "targets an app it did not start"},
		"references/walking.md":       {"You prepare everything before the launch", "Never the repository path, a copy of the tree, a worktree, a diff", "The diff checks are yours", "every file it read and every command it ran", "The walker loads no skill", "may read only this walking reference", "rules 3 to 9 of this list", "its answer verbatim"},
	} {
		var text string
		for _, f := range s.Files {
			if f.Path == path {
				text = f.Content
			}
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("bushi-evidence %s lacks %q", path, w)
			}
		}
	}
	text := skillText(s)
	for _, noise := range []string{"Evidence names the commit it was observed on", "<base-sha>", "<test names> fail on the base", "bushi evidence isolation", "may have read the change", "Checked by the author", "NOT isolated", "contact sheet", "at this commit", "Proven", "How it was checked", "<details>", "baseline the one a Bushi notice names, else the base per the gate", "whose declaration you cannot see (a writer's, or one from before a resume or compaction) counts as high-risk", "Load before you report a change as done", "| Type of change | Card |"} {
		if strings.Contains(text, noise) {
			t.Errorf("bushi-evidence still holds %q", noise)
		}
	}
}

// The evidence block carries only cards with media; what nothing shows stays in evidence.md.
func TestEvidenceBlockHoldsOnlyCardsWithMedia(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bushi-evidence", "bushi-pr-description"} {
		text := skillText(skillByName(t, skills, name))
		for _, gone := range []string{"Also checked", "Checked:", "Not checked"} {
			if strings.Contains(text, gone) {
				t.Errorf("%s still holds %q", name, gone)
			}
		}
	}
}

func TestPRDescriptionKeepsItsWidthsWhateverTheThresholds(t *testing.T) {
	th := DefaultThresholds
	th.SliceBudget = 500
	skills, err := Skills(th)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-pr-description"))
	for _, w := range []string{"width=\"400\"", "width=\"260\"", "width=\"760\"", "(400 in a pair, 260 in three, 760 stacked or alone)"} {
		if !strings.Contains(text, w) {
			t.Errorf("with a slice budget of 500, bushi-pr-description lacks %q", w)
		}
	}
	for _, w := range []string{"width=\"0\"", "width=\"500\""} {
		if strings.Contains(text, w) {
			t.Errorf("with a slice budget of 500, bushi-pr-description holds %q", w)
		}
	}
}

func TestPRDescriptionKeepsTheRepoTemplateRule(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-pr-description"))
	for _, w := range []string{"A repo template wins", "never merge them", "`assets/pr-template.md`", ".github/PULL_REQUEST_TEMPLATE/", "`bushi-evidence`", "$(git rev-parse --git-common-dir)/bushi/evidence/<branch>", "## Bushi task documents", "Never add a verdict word", "one card per criterion", "`Evidence in #<N>.`", "Both rules apply in every `publish` mode, `end` included.", "A tracker PR carries between the markers the cards of the block for each slice PR's last commit, copied unchanged and exempt from the stale row, then its own block's base-to-tip cards.", "names the slice PR that completes those criteria, never the tracker", "One card per criterion: a title stating it as a fact", "**The markers hold all the evidence.**", "goes between them too", "`Before (main branch)`", "Evidence in a later pull request that builds on this one, not open yet.", "update each of those lines to `Evidence in #<N>.`", "A banned word is allowed only quoted exactly as the user sees or types it", "Between the markers: `No images or video for this change.`", "Outside the cards and the template's own checklist, nothing says what was or was not checked", "the first slice of each substack targets the tracker, every other slice the previous slice's branch", "run `bushi capture check pr-block.md` in the evidence folder", "before anything is published"} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-pr-description lacks %q", w)
		}
	}
	for _, noise := range []string{"pointing to the tracker PR's evidence", "names the tree it was observed on", "its line names the commit", "keeps the block's own opening sentence", "The markers hold a `pr-block.md` or nothing", "which stay empty", "Only a change to that tooling itself names it", "never between them", "the first slice's the tracker", "Proven", "folded"} {
		if strings.Contains(text, noise) {
			t.Errorf("bushi-pr-description still holds %q", noise)
		}
	}
}

func TestPRDescriptionSizesMediaOnPublish(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-pr-description"))
	for _, w := range []string{"width=\"400\"` for each image of a pair", "`width=\"260\"` for each of three", "`width=\"760\"` for an image stacked or alone", "A video never sits in a table and takes no alt text", "alone in its own paragraph, where the block references it", "`--attach './<video>'`", "move each video's URL from the end of the body to its own paragraph", "no video after the evidence block or in a table"} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-pr-description lacks %q", w)
		}
	}
	for _, noise := range []string{"width=\"320\"", "alone on its line or in its cell", "so all share one size"} {
		if strings.Contains(text, noise) {
			t.Errorf("bushi-pr-description still holds %q", noise)
		}
	}
}

func TestWorkUnitCommitsIsAStandingSkill(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	s := skillByName(t, skills, "bushi-work-unit-commits")
	if strings.Contains(s.Description, "before each work-unit commit") || !strings.Contains(s.Description, "before the first commit") {
		t.Errorf("description %q still reads as a per-commit step", s.Description)
	}
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(style, "before each work-unit commit") {
		t.Error("the output style still loads bushi-work-unit-commits before each commit")
	}
	if _, path, _ := strings.Cut(style, "- High-risk path:"); !strings.Contains(strings.SplitN(path, "\n", 2)[0], "`bushi-work-unit-commits`") {
		t.Error("the high-risk path commits without naming bushi-work-unit-commits")
	}
}

// The skillkit style guide caps a skill body at 5,000 tokens, estimated as characters / 4.
func TestEvidenceSkillBodyStaysUnderTheTokenCap(t *testing.T) {
	b, err := os.ReadFile("skills/bushi-evidence/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCount(b); n/4 > 5000 {
		t.Errorf("bushi-evidence SKILL.md is %d characters, about %d tokens; the cap is 5000", n, n/4)
	}
}

// bushi-slice-plan stays in context for every later request of a planning session, so its
// body may not regrow the duplicated text it shed.
func TestSlicePlanSkillBodyStaysUnderItsTrimmedSize(t *testing.T) {
	b, err := os.ReadFile("skills/bushi-slice-plan/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCount(b); n/4 > 7000 {
		t.Errorf("bushi-slice-plan SKILL.md is %d characters, about %d tokens; the cap is 7000", n, n/4)
	}
}

func TestEvidenceSkillNeverBansWhatItsTemplateAsks(t *testing.T) {
	b, err := os.ReadFile("skills/bushi-evidence/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if strings.Contains(text, "How it was checked") && strings.Contains(text, "nor how or by whom it was checked") {
		t.Error("bushi-evidence bans how it was checked while its template folds under that title")
	}
	if strings.Contains(text, "fail without the change") && strings.Contains(text, "the new test failed first") {
		t.Error("bushi-evidence bans the base failure its template asks for")
	}
	for _, banned := range []string{"by whom", "failed first"} {
		if strings.Contains(text, banned) {
			t.Errorf("bushi-evidence brings back the ban on %q", banned)
		}
	}
}

// TestSlicingSkillsRecommendByTheLandingTest pins one landing test for the strategy: Stacked by default,
// Chain only when a slice exposes broken reachable behaviour no order avoids, or for one landing.
func TestSlicingSkillsRecommendByTheLandingTest(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"a slice lands safely when, merged alone, the base still builds, passes its suite and exposes no reachable behavior that does not work",
		"complete code that nothing calls yet lands safely",
		"the default",
		"order the slices so each entry point (command, flag, route, registration) arrives in the last slice of what it exposes",
		"or when the user wants the whole change to land at once",
	}
	gone := []string{
		"any slice that lands unreachable code until a later slice arrives",
		"A slice lands unreachable code until a later one arrives",
		"A slice lands unreachable or half-wired code",
		"derive the strategy recommendation from the dependency column",
		"justified by which slices ship reachable behavior alone",
	}
	for _, name := range []string{"bushi-slice-plan", "bushi-slice-diff"} {
		text := skillText(skillByName(t, skills, name))
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
		for _, g := range gone {
			if strings.Contains(text, g) {
				t.Errorf("%s still says %q", name, g)
			}
		}
	}
}

// TestSlicingSkillsDeliverBySubstack pins a substack as a delivery under both strategies, grouped
// per substack, with one tracker PR per substack under Chain, and behaviour-first slicing.
func TestSlicingSkillsDeliverBySubstack(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	plan := skillText(skillByName(t, skills, "bushi-slice-plan"))
	diff := skillText(skillByName(t, skills, "bushi-slice-diff"))
	for _, w := range []string{
		"each substack as its own stack once that substack's last PR is open",
		"A substack is a delivery under either strategy; `delivery` only says how its slices reach the base.",
		"one tracker PR lands the substack on the base when it ends, a new tracker PR for each substack",
		"a fast-forward after a merge commit, a reset after a squash or rebase merge",
		"cut by deliverable behavior first",
		"cut by layer or domain only when a behavior slice is still over the budget",
		"what can be checked when it lands",
	} {
		if !strings.Contains(plan, w) {
			t.Errorf("bushi-slice-plan lacks %q", w)
		}
	}
	for _, w := range []string{
		"each substack's PRs as their own stack once its last PR is open",
		"merge the tracker only after every slice planned for that landing is merged into it",
	} {
		if !strings.Contains(diff, w) {
			t.Errorf("bushi-slice-diff lacks %q", w)
		}
	}
	for _, g := range []string{
		"merge the tracker only after the chain is complete",
		"the tracker lands on the base when the substack ends, and the next substack continues on the same tracker from the new base",
		"sliced along natural boundaries (layer, domain, feature)",
	} {
		if strings.Contains(plan+diff, g) {
			t.Errorf("slicing skills still say %q", g)
		}
	}
}

func TestSkillsStateRulesWithoutUppercaseEmphasis(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	booster := regexp.MustCompile(`\b(MUST|NEVER|ALWAYS|STOP|ONLY|ASK|SHOW|BEFORE|HIGH|ONE|AND|NOT|IS|WHERE|WHETHER|THIS|ONCE|LAST|FINAL|DOES|COMBINED|CRITICAL|IMPORTANT)\b`)
	for _, s := range skills {
		for _, f := range s.Files {
			if found := booster.FindAllString(f.Content, -1); len(found) > 0 {
				t.Errorf("%s/%s emphasizes with uppercase words %v; state the rule and its reason in plain words", s.Name, f.Path, found)
			}
		}
	}
}

func TestWorkUnitCommitsLeavesTheHookChecksToItsReason(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-work-unit-commits"))
	for _, want := range []string{"its reason names the fix", "its row's `budget=<n>`", "git diff --numstat -M --cached <slice start>"} {
		if !strings.Contains(text, want) {
			t.Errorf("bushi-work-unit-commits lost %q", want)
		}
	}
	for _, listed := range []string{"added conflict markers", "a subject that is not a Conventional Commit", "asks about staged secrets"} {
		if strings.Contains(text, listed) {
			t.Errorf("bushi-work-unit-commits still lists the hook check %q", listed)
		}
	}
}

func TestBrowserSafetyGovernsEveryBrowserRun(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	safety := skillByName(t, skills, "bushi-browser-safety")
	if safety.Description == "" {
		t.Error("bushi-browser-safety has no description")
	}
	text := skillText(safety)
	for _, w := range []string{
		"Close every context and page you open",
		"use one browser instance",
		"never `fullPage`",
		"Put an explicit timeout on every navigation, wait, and action.",
		"unique `userDataDir`",
		"Never install or provision browsers or browser tooling",
		"## Concurrency budget (by available RAM)",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-browser-safety lacks %q", w)
		}
	}
	evidence := skillText(skillByName(t, skills, "bushi-evidence"))
	if !strings.Contains(evidence, "load `bushi-browser-safety`") {
		t.Error("bushi-evidence must load bushi-browser-safety before driving a browser")
	}
	if !strings.Contains(evidence, "evidence uses viewport screenshots only") {
		t.Error("bushi-evidence must keep its captures to viewport screenshots, which bushi-browser-safety would allow as fullPage deliverables")
	}
	if strings.Contains(evidence, "One browser instance, viewport screenshots only") {
		t.Error("bushi-evidence still restates the browser rules bushi-browser-safety owns")
	}
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(section(t, style, "### Code and conduct"), "load `bushi-browser-safety` before the first browser call") {
		t.Error("the user-interface rule must load bushi-browser-safety before the first browser call")
	}
}

func TestUISkillGuidesEveryUIChange(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	ui := skillText(skillByName(t, skills, "bushi-ui"))
	for _, want := range []string{
		"Load before the first edit of any change to a user interface",
		"Load `bushi-browser-safety` before the first browser call",
		"loading, empty, error and long-content states",
		"a criterion or declared out of scope with a reason",
		"a wireframe or a visual target",
		"a visual target when unsure",
		"at most eight items per screen",
		"A value with no project token is a conflict to report",
		"viewport screenshot at the reference's width",
		"in viewport-height steps",
		"compare region by region",
		"no difference is left, a round fixes nothing, or after three rounds",
		"Content that differs from the reference's sample data is not a difference",
		"Only the screens the request names change",
		"what you cannot fix and why, what conflicts with the project's design system, or what the reference leaves ambiguous",
		"only the user accepts one",
		"`### Reference checklist`",
		"without one, the close report gives them",
		"Without one, they go in the close report",
		"A difference in position, size, spacing or alignment is always one you can fix",
		"never add or change a project token yourself",
		"Build the narrow layout with the change, using the project's own breakpoints; never invent one",
		"at 375 pixels and at the desktop width",
		"The page never scrolls sideways",
		"scrolls inside its own container; it is never clipped with",
		"Never hide content at a narrow width to make it fit",
		"open it at 375 pixels and capture it",
		"clipped, overlapping, distorted or unreadable",
		"a desktop-only project",
		"breakage the base already had is a follow-up",
		"an emulated viewport, not a real device",
		"The reference loop runs only at the reference's width",
		"at most two fix rounds",
	} {
		if !strings.Contains(ui, want) {
			t.Errorf("bushi-ui lacks %q", want)
		}
	}
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(section(t, style, "### Code and conduct"), "and `bushi-ui` before the first edit") {
		t.Error("the user-interface rule must load bushi-ui before the first edit")
	}
	if !strings.Contains(style, "list `bushi-ui` under") {
		t.Error("a writer building a user interface must get bushi-ui to load")
	}
	plan := skillText(skillByName(t, skills, "bushi-slice-plan"))
	if !strings.Contains(plan, "load `bushi-ui` and write its reference checklist") {
		t.Error("bushi-slice-plan must hand the reference checklist to bushi-ui")
	}
}

func TestPRDescriptionGroupsStackedSlicePRs(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-pr-description"))
	for _, w := range []string{
		"group them with `gh stack link <bottom-pr> … <top-pr>`",
		"read back each PR's base and diff",
		"never delete a branch another open PR targets",
		"every branch lives in one repository",
		"read back each PR's base and diff (Commands)",
		"`gh pr view <n> --json baseRefName,additions,deletions,changedFiles`",
		"When the user asks to merge, merge through the stack (`gh stack merge`), or bottom-up after `gh stack unstack <stack>`",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-pr-description lacks %q", w)
		}
	}
}

func TestPRDescriptionPublishesTheEvidenceArtifactFromTheBlock(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-pr-description"))
	for _, w := range []string{
		"one artifact named `Evidence`",
		"mkdir -p scratch\n   bushi capture html pr-block.md --out scratch/evidence.html",
		"a hash mismatch included → the failure line, never a second attempt",
		"--rawfile",
		"--json headRefOid",
		"--jq '.artifact.body' | shasum -a 256",
		"Evidence artifact not published: <reason>.",
		"Never publish it unbound, rebind older evidence to a newer head, or delete an artifact.",
		"under a name other than `Evidence`",
		"--jq 'map({name,number,type,commit_oid})'",
		"No artifact's body, this one's or any other, is ever read back into the session",
		"its Evidence artifact, and a free artifact the user asked for",
		"with step 7's PUT under its own name, bound to the PR's remote head",
		"list the PR's artifacts first and ask the user when that name is taken",
		"any failure → one line, `Artifact not published: <reason>.`",
		"each PR's read-back carries its own Evidence artifact number, its failure line, or the first gate row's reason for no artifact",
		"change no PR's base, except as Bushi task documents allows: grouping a stack, and a merge the user asked for",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-pr-description lacks %q", w)
		}
	}
	if !strings.Contains(skillText(skillByName(t, skills, "bushi-evidence")), "as PR text or artifact") {
		t.Error("bushi-evidence does not say the artifact is published by bushi-pr-description")
	}
}

// Planning records where each kind of file or declaration goes, from the project's own sources, so
// the build and the close-time check compare against written rules instead of one sibling.
func TestSlicePlanRecordsWhereEachKindGoes(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	s := skillByName(t, skills, "bushi-slice-plan")
	for path, want := range map[string][]string{
		"SKILL.md":                {"Before forecasting, write `### Placement` per `references/placement.md`"},
		"references/placement.md": {"What the project wrote about its conventions or architecture, wherever it lives", "open the document; cite `path:line`", "What its tooling enforces", "What most existing files of that kind do", "One sibling is never a rule", "ask once, at the plan's stop", "Written beats siblings: a sibling that contradicts 1 is a deviation, never an exemplar", "`### Placement`", "`- <kind>: <path pattern>[; <form>], e.g. <exemplar path> (<source>)`", "A kind that appears while building gets its line before its first file"},
	} {
		var text string
		for _, f := range s.Files {
			if f.Path == path {
				text = f.Content
			}
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("bushi-slice-plan %s lacks %q", path, w)
			}
		}
	}
}

// Every code change is checked against where the project keeps each kind before it is called done,
// small tasks and tasks with no task document included, and a deviation ends the pass.
func TestEvidenceChecksPlacementBeforePreparing(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	s := skillByName(t, skills, "bushi-evidence")
	for path, want := range map[string][]string{
		"SKILL.md":                {"Then check placement per `references/placement.md`, before anything is prepared.", "a placement deviation, ", "- `references/placement.md`"},
		"references/placement.md": {"list every file and every top-level declaration (constant, type, schema, helper) the diff adds", "the task document's `### Placement` line for its kind", "for a kind with no line, or with no task document", "opened, cited `path:line`", "what its tooling enforces", "what most existing files of that kind do", "Written beats siblings", "A deviation ends the pass like a criterion not met", "with the rule's source and one exemplar path", "`Placement: <n> added, <deviations or none>`", "never in the block"},
	} {
		var text string
		for _, f := range s.Files {
			if f.Path == path {
				text = f.Content
			}
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("bushi-evidence %s lacks %q", path, w)
			}
		}
	}
}

func reviewFile(t *testing.T, path string) string {
	t.Helper()
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range skillByName(t, skills, "bushi-review").Files {
		if f.Path == path {
			return f.Content
		}
	}
	t.Fatalf("bushi-review has no %s", path)
	return ""
}

func TestReviewLaunchesTheLightReviewerUnderOneFixedNamePerLens(t *testing.T) {
	dispatch := reviewFile(t, "references/dispatch.md")
	for _, lens := range []string{"Risk", "Readability", "Reliability", "Resilience", "Architecture", "Spec"} {
		rules := "references/review-" + strings.ToLower(lens) + ".md"
		if row := fmt.Sprintf("| %s | `%s lens` | `%s` |", lens, lens, rules); !strings.Contains(dispatch, row) {
			t.Errorf("dispatch.md lacks the row %q", row)
		}
		reviewFile(t, rules)
	}
	refute := reviewFile(t, "references/refute.md")
	for text, wants := range map[string][]string{
		dispatch: {"`bushi-review-lens`", "exactly the Label of its row, on every runtime and in every run", "Pass no model or effort"},
		refute:   {"`Refuter #<finding-number>`", "`bushi-review-lens`"},
	} {
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("bushi-review lacks %q", want)
			}
		}
	}
	for _, gone := range []string{"claude -p", "--setting-sources", "general sub-agent"} {
		if strings.Contains(dispatch+refute, gone) {
			t.Errorf("bushi-review still launches lenses through %q", gone)
		}
	}
}

func TestReviewNamesOnlySkillsBushiShips(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-review"))
	for _, gone := range []string{"pr-comments", "pr-map", "review-6-lens"} {
		if strings.Contains(text, gone) {
			t.Errorf("bushi-review still names %q", gone)
		}
	}
	if n, own := strings.Count(text, "slice-diff"), strings.Count(text, "bushi-slice-diff"); own == 0 || n != own {
		t.Errorf("slice-diff appears %d times, %d of them as bushi-slice-diff", n, own)
	}
}

// The conversation settles what the reviewer cannot ask, launches it and shows its report; the review's own rules stay
// out of the conversation.
func TestTheConversationOnlySettlesLaunchesAndRelaysAReview(t *testing.T) {
	entry := reviewFile(t, "SKILL.md")
	for _, want := range []string{
		"| A PR |", "| One commit, a merge included |", "| Uncommitted work |", "| A range `A..B` |", "| The current branch |", "Resolve both to full SHAs once",
		"`git fetch origin '<baseRefName>' pull/<n>/head`", "each single quote inside it written as `'\\''`", "`.bushi/tasks/`",
		"Launch exactly one `bushi-reviewer`", "`Review of <what>`", "`references/coordinate.md`", "Pass no model or effort",
		"is not the report", "one word", "print it exactly as it came", "launch it once more", "Before printing a report whose coverage has no `failed:`, record it", "Tell the user of any other error in one line", "Never review in this conversation instead",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("SKILL.md lacks %q", want)
		}
	}
	for _, gone := range []string{"🔴", "Refuter", "bushi-review-lens"} {
		if strings.Contains(entry, gone) {
			t.Errorf("SKILL.md holds %q, which only the reviewer needs", gone)
		}
	}
}

// Launched by the workflow, a review asks nothing, leaves its report out of the reply and ends in fixes.
func TestTheWorkflowLaunchesAReviewWithoutAsking(t *testing.T) {
	_, auto, found := strings.Cut(reviewFile(t, "SKILL.md"), "\n## Automatic launch\n")
	if !found {
		t.Fatal("SKILL.md has no Automatic launch section")
	}
	auto, _, _ = strings.Cut(auto, "\n## ")
	for _, want := range []string{
		"Ask nothing", "with no time estimate",
		"pass `no spec` when a verifier will follow", "pre-existing", "Leave Minor and Trivial findings unfixed", "The verifier starts only when no review is pending and the last fixes are committed",
		"When the first review's batch fixes a Critical, review that batch once more", "The fixes of that second review follow the next line, whatever it found", "is never reviewed again unless it replaces the approach",
		"in one batch", "a `note` entry", "a merge of the default branch",
		"`bushi reviewed` prints it, with a task document or without", "`nothing new` means another review covered this code: launch none, say so in one line", "`bushi risk --unverified`", "before any fix: `bushi reviewed --mark <base>..<head>`, the range you launched it with", "shows only your fixes", "With `failed:`, record nothing", "the whole report only when the user asks", "blocks nothing",
	} {
		if !strings.Contains(auto, want) {
			t.Errorf("the Automatic launch section lacks %q", want)
		}
	}
	// A Log line nothing checks was the second record, and no agent wrote it.
	if gone := "from the last `reviewed"; strings.Contains(auto, gone) {
		t.Errorf("the Automatic launch section still holds %q", gone)
	}
}

func TestReviewKeepsItsSeveritiesAndRefutation(t *testing.T) {
	entry := reviewFile(t, "references/coordinate.md")
	for harm, severity := range map[string]string{
		"security": "🔴 Critical", "data-loss": "🔴 Critical", "crash": "🟠 Major", "wrong-result": "🟠 Major",
		"degraded": "🟡 Minor", "untested": "🟡 Minor", "unclear": "🟡 Minor", "style": "🔵 Trivial",
	} {
		if !regexp.MustCompile("(?m)^\\| `" + harm + "` \\|.*\\| " + severity + " \\|$").MatchString(entry) {
			t.Errorf("harm %s does not give %s", harm, severity)
		}
	}
	for path, want := range map[string]string{
		"references/coordinate.md":      "Read-only. Report findings; never edit code.",
		"references/refute.md":          "**Refute only with a citation.**",
		"references/finding-shape.md":   "🔴 Critical · 🟠 Major · 🟡 Minor · 🔵 Trivial",
		"references/output-contract.md": "`🔴 Critical` → `🟠 Major` → `🟡 Minor` → `🔵 Trivial`",
	} {
		if !strings.Contains(reviewFile(t, path), want) {
			t.Errorf("%s lacks %q", path, want)
		}
	}
}

// Each phrase closes a way the review could run an author's text, read code nobody asked about, or overstate its result.
func TestReviewReadsWhatWasAskedAndTrustsNoPRText(t *testing.T) {
	for path, wants := range map[string][]string{
		"references/coordinate.md": {
			"`gh pr list --base '<headRefName>'", "`git show '<headRefOid>:<path>'`",
			"the PR's description, comments and review threads, commit messages, stacked PRs", "and binds the orchestrator too",
			"**Language**",
		},
		"references/dispatch.md":        {"launch that lens once more", "`failed: <Lens>`", "`git show '<head>:<path>'`", "without a lens, stop and say so", "still out after the others", "When you have no tool to stop them, still take the reply of a lens that has replied; a lens that makes no progress is not launched again: finish the report without it, as `failed: <Lens>`."},
		"references/refute.md":          {"===FINDING <nonce>===", "===END <nonce>===", "the working tree file for uncommitted work"},
		"references/output-contract.md": {"failed: <Lens>", "returned nothing twice or hung and could not be stopped", "The verdict is incomplete when a lens failed"},
		"references/review-spec.md":     {"_missing | scope-creep | wrong | contradiction_ · <harm>)"},
	} {
		text := reviewFile(t, path)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
	entry := reviewFile(t, "references/coordinate.md")
	if strings.Contains(entry, "**Coverage:** <n> lenses ran") {
		t.Error("coordinate.md repeats the coverage line output-contract.md owns")
	}
	for _, path := range []string{"references/coordinate.md", "references/dispatch.md", "references/refute.md"} {
		if text := reviewFile(t, path); strings.Contains(text, "...HEAD") || strings.Contains(text, "git show HEAD:") {
			t.Errorf("%s reads HEAD, which may not be what was asked and moves during the review", path)
		}
	}
}

// The API refuses a prompt that asks the model to write out its reasoning, and a refused refuter leaves its finding unchallenged.
func TestReviewAsksRefutersForEvidenceNotReasoning(t *testing.T) {
	refute := reviewFile(t, "references/refute.md")
	if want := "Before the verdict, list what you checked, one short line each: `<file>:<line>` and what the code there shows"; !strings.Contains(refute, want) {
		t.Errorf("refute.md lacks %q", want)
	}
	for _, gone := range []string{"Reason freely", "deliberation"} {
		if strings.Contains(refute, gone) {
			t.Errorf("refute.md asks for reasoning with %q", gone)
		}
	}
}

// Lenses and refuters see only their prompt, so the quoting rule must be in it, not only in coordinate.md.
func TestReviewPromptsCarryTheWholeQuotingRule(t *testing.T) {
	rule := "in single quotes, each single quote inside it written as `'\\''`; inside `bash -c` it goes only as an argument, `bash -c 'git show \"$1\" | head' _ '<head>:<path>'`"
	for _, path := range []string{"references/coordinate.md", "references/dispatch.md", "references/refute.md"} {
		if !strings.Contains(reviewFile(t, path), rule) {
			t.Errorf("%s lacks the quoting rule", path)
		}
	}
	entry := reviewFile(t, "references/coordinate.md")
	for _, want := range []string{"`git -C \"$(git rev-parse --show-toplevel)\" ls-files --others --exclude-standard`"} {
		if !strings.Contains(entry, want) {
			t.Errorf("coordinate.md lacks %q", want)
		}
	}
	for _, want := range []string{"New files, in no diff: `<new-files>`", "`git grep -e '<pattern>' <head>`", "every path and every pattern copied from the diff goes"} {
		if strings.Contains(reviewFile(t, "references/dispatch.md"), want) {
			continue
		}
		t.Errorf("dispatch.md lacks %q", want)
	}
	for _, want := range []string{"`git grep -e '<pattern>' <head>`", "every path and every pattern copied from the finding or the code goes"} {
		if !strings.Contains(reviewFile(t, "references/refute.md"), want) {
			t.Errorf("refute.md lacks %q", want)
		}
	}
}
