---
name: bushi-pr-description
description: "Writes the description of your own PR: fills the repo's PR template (or its own), always carries the evidence block, says what went unchecked, invents nothing. Use whenever a PR is about to be opened or its body updated: 'open the PR', 'write the PR description', 'fill the template', 'update the PR body'. Proving it works first → bushi-evidence."
license: Apache-2.0
metadata:
  author: pedro-villarreal(pavp)
  version: "1.0"
---

## Activation Contract

Load when the description of a PR for the user's own change is about to be written, filled, or updated: opening the PR, "write the description", a template to fill, a body gone stale after new commits.

Do NOT load to prove the change works (→ `bushi-evidence`), to comment on a PR, or to read someone else's PR.

## Hard Rules

- **Never invent.** A number, a result, "tested", or a ticked checkbox appears only when you observed it or the evidence package states it. What was not observed is never claimed; a criterion not checked shows as such in its evidence.
- **Evidence is always there**, in any template: before and after for a change to existing behavior, after alone for something new. Its source is the `pr-block.md` that `bushi-evidence` wrote, when there is one, presented per Evidence shape between its markers: built only from that block, never from `evidence.md` or the session; every number, command, output and media reference it posts copied literally; only layout changes. No usable block → the evidence gate decides; never write a "before" you did not observe, nor one for something that did not exist.
- **The markers hold all the evidence.** Evidence from anywhere else (this session, a QA run, the user's notes) goes between them too, its media included, in the block's shape and bans (`bushi-evidence` Output Contract): one card per criterion with its media, criteria with nothing visual under `Also checked`, headed `Checked:` when no card comes before it, `Not checked` only for something real; never a CI result, commit id, test name or path. Checked on another tree than this PR's → a `Not checked` item says, in plain words, that this change was not checked on its own. A check that breaks something on purpose (a test removed to see the gate fail) stays; undoing it afterwards (the test put back) is never mentioned. A before, when the rule above calls for one, is the same input run on the target branch; not run there but observed on another branch → the column header says where (`Before (main branch)`), and a `Not checked` item says the difference includes the earlier pull requests this one builds on; observed nowhere → `not run on <target>`, never the result you expect. A later block replaces it.
- **No Not verified section.** What a reviewer must still check lives in the evidence: the block's `Not checked` line, each item with the reason and where or how to check it; a check that was not independent is stated once, there and nowhere else. Everything else in that line goes nowhere: confirmations (the evidence still holds, nothing that runs changed), why a check was not needed, the branch's history (commits, rebases, SHAs), how it was checked, a criterion with nothing to run (the reviewer reads the code), and disclaimers this PR cannot affect (other browsers, load, edge cases).
- **Lead with the problem.** The first paragraph says what was wrong or missing, for whom, and how it showed up. Changes are grouped by area, never a list of commits.
- **A repo template wins.** Keep its sections, order, and wording, and never move, merge or reorder a section: the evidence goes inside the template's own evidence section wherever it stands, even last, with its markers; do what its comments ask (delete options that do not apply, ask for a ticket) and remove the comments once done. Add only what it lacks of Evidence: into its evidence section (screenshots, demo, evidence, testing), else a `## 🔍 Evidence` section right after its summary, before its changes. A section of its own for what was not tested or known limitations holds only the criteria not checked, each with where to check it, else its convention for none. Never add sections it did not ask for.
- **Ask, never guess, a ticket** the template has a slot for and nothing you read names (the ask, the branch, commits, the evidence block); the user says there is none → the template's convention, else `NO-TICKET`. Never leave a placeholder in the draft.
- **Name the check, never the tooling.** Nothing published names a skill, agent, model, prompt or workflow, nor its private terms (walk, package, round, pr-block): say what was checked (`the before/after check did not run: the app needs a database this environment lacks`). A banned word is allowed only quoted exactly as the user sees or types it in the product (an option label, a command, a message), in quotes or code; never as a description of how the work was done.
- **A security fix states impact only**: no reproduction, payload, input, or path that triggers it.
- **No attribution footer** ("Generated with…", AI co-author lines) unless the template asks for one.
- **Updating an open PR**: read its current description first; keep what a person wrote that still holds, replace what the new commits made stale, and swap only the content between the evidence markers, rebuilt from the package every time, never kept from the published text; an older marker pair from an earlier evidence tool counts as them and is replaced by the current pair. Never wipe it.
- **Publish only the description.** Never push, rebase, or merge; a branch missing on the remote → ask before anything else.
- **Media are never replaced by words.** Before publishing a block with media, check the forge can upload them (Commands); it cannot → do not publish: name the media, the blocker and the command to run where upload works, and STOP. Never drop a medium or write `screenshots` in its place.
- **Language**: the one the repo's template and recent PRs use; none → English.

## Decision Gates

Template — first that answers (Commands lists where to look):

| Found | Use |
|---|---|
| One template in the repo | That template |
| Several | Ask which one; never merge them |
| None | `assets/pr-template.md` |

Evidence for this commit, first row that matches:

The block lives in the git common directory, which file search tools skip: list it with `ls "$(git rev-parse --git-common-dir)/bushi/evidence/<branch>"`, branch slashes turned into `-`, one folder per short commit (`-uncommitted` for a tree that was not committed).

| Found | Action |
|---|---|
| A `pr-block.md` that states a criterion not met or an unrequested difference, or whose `evidence.md` `Diff checks:` line lists a removed or loosened assertion (read, never posted) | No description: name each one and what it showed, say the change goes back to whoever builds, and STOP |
| A `pr-block.md` in `HEAD`'s short-commit folder, never a `-uncommitted` one | Present it between the markers per Evidence shape |
| A `pr-block.md` for an earlier commit of this branch, and `git range-diff` from that commit's base to `HEAD` shows this PR's own changes unchanged in files that run, and the suite passes at `HEAD` | Present it |
| A `pr-block.md` for any other commit | Stale: never publish it; load `bushi-evidence` and run it again |
| No block, and every criterion is `none` (docs, comments, formatting, tooling config; never text an agent follows or a refactor) | Between the markers: `Nothing runs differently; only the text changed.` |
| No block, and the user asked to skip or limit checking | Do not run `bushi-evidence`: evidence between the markers, from what was observed; nothing observed → only `Not checked: <what> (<how to check it>)` |
| No block | Load `bushi-evidence` and run it first, then come back |

Evidence shape, from `pr-block.md`, between exactly one pair of `<!-- evidence:start -->` and `<!-- evidence:end -->`: its cards, `Also checked` or `Checked:` list and `Not checked` line copied literally; nothing else from the block is posted, its own marker lines (old or new) included. Never add a verdict word (READY, PASS, FAIL) or a count the block does not state. After upload every image is `<img src="<url>" alt="<alt>" width="<w>">`: `width="{{.ImageWidths.Pair}}"` for each image of a pair, `width="{{.ImageWidths.Triple}}"` for each of three, `width="{{.ImageWidths.Single}}"` for an image stacked or alone. A video never sits in a table and takes no alt text: its URL sits alone in its own paragraph, where the block references it, so GitHub plays it.

Diff checks are never posted: Changes names a replaced test or a new dependency under its area, read from the diff. The record (branch, commits, kinds) stays in the evidence folder, never in the PR.

Publish:

| The request | Action |
|---|---|
| Says to open, create, or update the PR | Publish, then read back |
| Asks only for the description | Show the draft and the command; STOP |

## Execution Steps

1. Find the template per the gate; read the title convention (template comments, CONTRIBUTING, recent merged PR titles); none → a Conventional Commit title.
2. Resolve the evidence per the gate; read the PR's target branch from the block (`against <target>`), else the user, else the default branch.
3. Gather facts from the user's ask, the ticket, the diff (`git diff <target>...HEAD --stat`, then the diff), and the evidence package: problem, changes by area, type, what is left out.
4. Fill each template section where it stands, top to bottom, never reordering: the problem in its summary, the evidence block with its markers in its evidence section, the changes, the checklist ticked only where true. Details (trade-offs, migrations, what did not work, what is left) only when a reviewer needs them; nothing to say → delete that section, never fill it with `None`. ELI5 goes in when the template has a slot for it, or with the own template.
5. A slice of a stack: the summary names the PR it builds on (`Builds on #<n>`) when that PR exists, and the PR targets that slice's branch. Opening a PR that carries the evidence other open PRs point to → update each of those lines to `Evidence in #<N>.`
6. Publish or show per the gate. Publishing, in two passes: from the evidence folder, publish with every medium attached: an image written `![<alt>](./<file>)` (never `<img src="./…">`, which the upload does not rewrite) and attached as `--attach './<image>#<alt>'`; a video attached as `--attach './<video>'` with no alt text (the upload refuses one), its `./<video>` line left in place, since the upload appends its URL after the body instead. Then read the body back, turn each image into its `<img … width="<w>">` per Evidence shape, move each video's URL from the end of the body to its own paragraph in place of its `./<video>` line, and update the body once more with nothing attached. Then read the description back.

## Output Contract

The draft: a title line, then the description, then the command that publishes it.

After publishing, reply with the PR URL and the read-back, each observed: evidence markers present · every sentence, before, after and result, and every command and media reference in `pr-block.md` found literally in the published description, checked one by one with a search, never by eye (a `\|` escaped for a table matches `|` outside it) · no `./` reference left · every image or video URL loads, every image has the width of its place ({{.ImageWidths.Pair}} in a pair, {{.ImageWidths.Triple}} in three, {{.ImageWidths.Single}} stacked or alone), no video after the evidence block or in a table, each alone in its paragraph where the block references it, and every video renders as a player, never a bare link (the rendered body holds one `<video>` per video) · placeholders and template comments gone. A failed check → say which and fix it with one update, never claim it done.

Commands:

| Capability | GitHub (`gh`) | Run |
|---|---|---|
| Find the template | `.github/pull_request_template.md`, `pull_request_template.md`, `docs/pull_request_template.md` (any case), or a `.github/PULL_REQUEST_TEMPLATE/` directory | yes, read-only |
| Recent title convention | `gh pr list --state merged --limit 15 --json title` | yes, read-only |
| Open the PR | `gh pr create --base <target> --title <title> --body-file <description.md> --attach './<image>#<alt>' --attach './<video>' …` | only per the publish gate |
| Update an open PR | `gh pr view <n> --json body`, then `gh pr edit <n> --body-file <description.md> --attach './<image>#<alt>' --attach './<video>' …` | only per the publish gate |
| Check upload support | `gh pr edit --help` lists `--attach` | yes, read-only |
| Read back | `gh pr view <n> --json body,url`; rendered: `gh api -H "Accept: application/vnd.github.html+json" repos/{owner}/{repo}/pulls/<n> -q .body_html` | yes, after publishing |

## Bushi task documents

This section is Bushi's own; where it conflicts with the rules above, it wins.

- In a Bushi task, take the ticket and the problem from its task document (L1 and `## Specs`) before asking.
- A slice's PR targets the branch its slice row and `delivery` give; under `delivery: chain` the first slice of each substack targets the tracker, every other slice the previous slice's branch.
- A slice's PR carries the evidence block of the criteria its slice completes. A slice that completes none carries one line between the markers, `Evidence in #<N>.`, naming the PR that carries the evidence for the criteria its tasks cite, never drafted prose; that PR not open yet → `Evidence in a later pull request that builds on this one, not open yet.` Under `publish: end` a slice PR carries only that line, pointing to the tracker PR's evidence.
- Load this skill only when the user asked for a PR or its description. Without a remote, or when no PR was asked for, the close report carries the evidence instead.

## References

- `assets/pr-template.md`: the template used when the repo has none.
