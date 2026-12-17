---
name: bushi-pr-description
description: "Writes the description of your own PR: fills the repo's PR template (or its own), always carries the evidence block, shows only what was observed, invents nothing. Use whenever a PR is about to be opened or its body updated: 'open the PR', 'write the PR description', 'fill the template', 'update the PR body'. Proving it works first → bushi-evidence."
license: Apache-2.0
metadata:
  author: pedro-villarreal(pavp)
  version: "1.0"
---

## Activation Contract

Load when the description of a PR for the user's own change is about to be written, filled, or updated: opening the PR, "write the description", a template to fill, a body gone stale after new commits.

Do not load to prove the change works (→ `bushi-evidence`), to comment on a PR, or to read someone else's PR.

## Hard Rules

- **Never invent.** A number, a result, "tested", or a ticked checkbox appears only when you observed it or the evidence package states it. What was not observed is never claimed.
- **Evidence is always there**, in any template: its cards, or the single line `No images or video for this change.`; a card shows before and after for a change to existing behavior, after alone for something new. Its source is the `pr-block.md` that `bushi-evidence` wrote, when there is one, presented per Evidence shape between its markers: built only from that block, never from `evidence.md` or the session; every number, command, output and media reference it posts copied literally; only layout changes. No usable block → the evidence gate decides; never write a "before" you did not observe, nor one for something that did not exist.
- **The markers hold all the evidence.** Evidence from anywhere else (this session, a QA run, the user's notes) goes between them too, its media included, in the block's shape and bans (`bushi-evidence` Output Contract): one card per criterion with its media and nothing else, so evidence with no image or video is not posted; never a CI result, commit id, test name or path. A check that breaks something on purpose (a test removed to see the gate fail) stays in its card when it has one; undoing it afterwards (the test put back) is never mentioned. A before, when the rule above calls for one, is the same input run on the target branch; not run there but observed on another branch → the column header says where (`Before (main branch)`); observed nowhere → that column reads `not run on <target>`, never the result you expect. A later block replaces it.
- **No Not verified section.** Outside the cards and the template's own checklist, nothing says what was or was not checked: no confirmations (the evidence still holds, nothing that runs changed), no reason a check was not needed, no branch history (commits, rebases, SHAs), no account of how it was checked, no disclaimers (other browsers, load, edge cases).
- **Lead with the problem.** The first paragraph says what was wrong or missing, for whom, and how it showed up. Changes are grouped by area, never a list of commits.
- **A repo template wins.** Keep its sections, order, and wording, and never move, merge or reorder a section: the evidence goes inside the template's own evidence section wherever it stands, even last, with its markers; do what its comments ask (delete options that do not apply, ask for a ticket) and remove the comments once done. Add only what it lacks of Evidence: into its evidence section (screenshots, demo, evidence, testing), else a `## 🔍 Evidence` section right after its summary, before its changes. A section of its own for what was not tested or known limitations takes its convention for none, else it is deleted like any section with nothing to say. Never add sections it did not ask for.
- **Ask, never guess, a ticket** the template has a slot for and nothing you read names (the ask, the branch, commits, the evidence block); the user says there is none → the template's convention, else `NO-TICKET`. Never leave a placeholder in the draft.
- **Name the check, never the tooling.** Nothing published names a skill, agent, model, prompt or workflow, nor its private terms (walk, package, round, pr-block): say what was checked (`the same request before and after, as a viewer`). A banned word is allowed only quoted exactly as the user sees or types it in the product (an option label, a command, a message), in quotes or code; never as a description of how the work was done.
- **A security fix states impact only**: no reproduction, payload, input, or path that triggers it.
- **No attribution footer** ("Generated with…", AI co-author lines) unless the template asks for one.
- **Updating an open PR**: read its current description first; keep what a person wrote that still holds, replace what the new commits made stale, and swap only the content between the evidence markers, rebuilt from the package every time, never kept from the published text; an older marker pair from an earlier evidence tool counts as them and is replaced by the current pair. Never wipe it.
- **Publish only the description, its Evidence artifact, and a free artifact the user asked for.** Never push, rebase, or merge, and change no PR's base, except as Bushi task documents allows: grouping a stack, and a merge the user asked for; a branch missing on the remote → ask before anything else.
- **Media are never replaced by words.** Before publishing a block with media, check the forge can upload them (Commands); it cannot → do not publish: name the media, the blocker and the command to run where upload works, and stop. Never drop a medium or write `screenshots` in its place.
- **Language**: the one the repo's template and recent PRs use; none → English.
- **The Evidence artifact repeats the block, never replaces it.** On github.com, once the description is published and read back, a block with at least one card is also published as one artifact named `Evidence`, built only by `bushi capture html` from that `pr-block.md`, bound to the full commit it was checked on, and only while that commit is the PR's head on the remote. No artifact's body, this one's or any other, is ever read back into the session: list a PR's artifacts only with the listing command (Commands), build the request with `jq --rawfile` and read back only number, type, commit and a hash. Any failure → one line, `Evidence artifact not published: <reason>.`, and the PR stays as it is. Never publish it unbound, rebind older evidence to a newer head, or delete an artifact.
- **A free HTML artifact only on request.** When the user asks for an artifact of their own, publish it under a name other than `Evidence`, holding no evidence cards, with step 7's PUT under its own name, bound to the PR's remote head (`--json headRefOid`), reading back only `--jq '{number,type,commit_oid}'`: list the PR's artifacts first and ask the user when that name is taken; any failure → one line, `Artifact not published: <reason>.`; it is never the evidence.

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
| A `pr-block.md` that states a criterion not met or an unrequested difference, or whose `evidence.md` `Diff checks:` line lists a removed or loosened assertion (read, never posted) | No description: name each one and what it showed, say the change goes back to whoever builds, and stop |
| A `pr-block.md` in `HEAD`'s short-commit folder, never a `-uncommitted` one | Present it between the markers per Evidence shape |
| A `pr-block.md` for an earlier commit of this branch, and `git range-diff` from that commit's base to `HEAD` shows this PR's own changes unchanged in files that run, and the suite passes at `HEAD` | Present it |
| A `pr-block.md` for any other commit | Stale: never publish it; load `bushi-evidence` and run it again |
| No block, and every criterion is `none` (docs, comments, formatting, tooling config; never text an agent follows or a refactor) | Between the markers: `No images or video for this change.` |
| No block, and the user asked to skip or limit checking | Do not run `bushi-evidence`: cards with images or video between the markers, from what was observed; none → `No images or video for this change.` |
| No block | Load `bushi-evidence` and run it first, then come back |

Evidence shape, from `pr-block.md`, between exactly one pair of `<!-- evidence:start -->` and `<!-- evidence:end -->`: its cards, or its single line, copied literally; nothing else from the block is posted, its own marker lines (old or new) included. Never add a verdict word (READY, PASS, FAIL) or a count the block does not state. After upload every image is `<img src="<url>" alt="<alt>" width="<w>">`: `width="{{.ImageWidths.Pair}}"` for each image of a pair, `width="{{.ImageWidths.Triple}}"` for each of three, `width="{{.ImageWidths.Single}}"` for an image stacked or alone. A video never sits in a table and takes no alt text: its URL sits alone in its own paragraph, where the block references it, so GitHub plays it.

Diff checks are never posted: Changes names a replaced test or a new dependency under its area, read from the diff. The record (branch, commits, kinds) stays in the evidence folder, never in the PR.

Publish:

| The request | Action |
|---|---|
| Says to open, create, or update the PR | Publish, then read back |
| Asks only for the description | Show the draft and the command; stop |

Evidence artifact, first row that matches:

| Found | Action |
|---|---|
| Not github.com, nothing published, or the block holds only its single line or an `Evidence in` line | No artifact |
| The block's commit (`git rev-parse <short commit>`) is not the PR's remote head (`gh pr view <n> --json headRefOid`) | No artifact; the failure line says the evidence is for an older commit |
| Otherwise | Publish it per step 7 |

## Execution Steps

1. Find the template per the gate; read the title convention (template comments, CONTRIBUTING, recent merged PR titles); none → a Conventional Commit title.
2. Resolve the evidence per the gate; read the PR's target branch from the block (`against <target>`), else the user, else the default branch. When the evidence has a `pr-block.md`, run `bushi capture check pr-block.md` in the evidence folder; exit 1 → write back the alt text it prints for each image it names, in `pr-block.md`, before anything is published.
3. Gather facts from the user's ask, the ticket, the diff (`git diff <target>...HEAD --stat`, then the diff), and the evidence package: problem, changes by area, type, what the change leaves out of scope.
4. Fill each template section where it stands, top to bottom, never reordering: the problem in its summary, the evidence block with its markers in its evidence section, the changes, the checklist ticked only where true. Details (trade-offs, migrations, what did not work, what is left) only when a reviewer needs them; nothing to say → delete that section, never fill it with `None`. ELI5 goes in when the template has a slot for it, or with the own template.
5. A slice of a stack: the summary names the PR it builds on (`Builds on #<n>`) when that PR exists, and the PR targets that slice's branch. Opening a PR that carries the evidence other open PRs point to → update each of those lines to `Evidence in #<N>.`
6. Publish or show per the gate. Publishing, in two passes: from the evidence folder, publish with every medium attached: an image written `![<alt>](./<file>)` (never `<img src="./…">`, which the upload does not rewrite) and attached as `--attach './<image>#<alt>'`; a video attached as `--attach './<video>'` with no alt text (the upload refuses one), its `./<video>` line left in place, since the upload appends its URL after the body instead. Then read the body back, turn each image into its `<img … width="<w>">` per Evidence shape, move each video's URL from the end of the body to its own paragraph in place of its `./<video>` line, and update the body once more with nothing attached. Then read the description back.
7. The Evidence artifact, per its gate, from the evidence folder; a step that fails ends it with the failure line:

   ```bash
   mkdir -p scratch
   bushi capture html pr-block.md --out scratch/evidence.html
   jq -n --rawfile b scratch/evidence.html --arg c <full commit> '{type:"embedded_html",commit_oid:$c,body:$b}' \
     | gh api -X PUT repos/{owner}/{repo}/pulls/<n>/artifacts/Evidence --input - --jq '{number,type,commit_oid}'
   gh api repos/{owner}/{repo}/pulls/<n>/artifacts/<number> --jq '.artifact.body' | shasum -a 256
   { cat scratch/evidence.html; echo; } | shasum -a 256
   ```

   The read-back holds: type `embedded_html`, the full commit, both hashes equal. A name already holding another type (409), a body over the cap, or any other error, a hash mismatch included → the failure line, never a second attempt. A tracker PR's artifact comes from its own base-to-tip block.

## Output Contract

The draft: a title line, then the description, then the command that publishes it.

After publishing, reply with the PR URL and the read-back, each observed: evidence markers present · every sentence, before, after and result, and every command and media reference in `pr-block.md` found literally in the published description, checked one by one with a search, never by eye (a `\|` escaped for a table matches `|` outside it) · no `./` reference left · every image or video URL loads, every image has the width of its place ({{.ImageWidths.Pair}} in a pair, {{.ImageWidths.Triple}} in three, {{.ImageWidths.Single}} stacked or alone), no video after the evidence block or in a table, each alone in its paragraph where the block references it, and every video renders as a player, never a bare link (the rendered body holds one `<video>` per video) · placeholders and template comments gone · the Evidence artifact's number, type, commit and equal hashes, or its failure line. Opening several PRs, each PR's read-back carries its own Evidence artifact number, its failure line, or the first gate row's reason for no artifact (an `Evidence in` line, the single line, not github.com); a PR with none of these is not done. A failed check → say which and fix it with one update, never claim it done.

Commands:

| Capability | GitHub (`gh`) | Run |
|---|---|---|
| Find the template | `.github/pull_request_template.md`, `pull_request_template.md`, `docs/pull_request_template.md` (any case), or a `.github/PULL_REQUEST_TEMPLATE/` directory | yes, read-only |
| Recent title convention | `gh pr list --state merged --limit 15 --json title` | yes, read-only |
| Open the PR | `gh pr create --base <target> --title <title> --body-file <description.md> --attach './<image>#<alt>' --attach './<video>' …` | only per the publish gate |
| Update an open PR | `gh pr view <n> --json body`, then `gh pr edit <n> --body-file <description.md> --attach './<image>#<alt>' --attach './<video>' …` | only per the publish gate |
| List a PR's artifacts, never their bodies | `gh api repos/{owner}/{repo}/pulls/<n>/artifacts --jq 'map({name,number,type,commit_oid})'` | yes, read-only |
| Read back a PR's base and diff | `gh pr view <n> --json baseRefName,additions,deletions,changedFiles` | yes, read-only |
| Check upload support | `gh pr edit --help` lists `--attach` | yes, read-only |
| Read back | `gh pr view <n> --json body,url`; rendered: `gh api -H "Accept: application/vnd.github.html+json" repos/{owner}/{repo}/pulls/<n> -q .body_html` | yes, after publishing |

## Bushi task documents

This section is Bushi's own; where it conflicts with the rules above, it wins.

- In a Bushi task, take the ticket and the problem from its task document (L1 and `## Specs`) before asking.
- A slice's PR targets the branch its slice row and `delivery` give; under `delivery: chain` the first slice of each substack targets the tracker, every other slice the previous slice's branch.
- A slice's PR carries the evidence block of the criteria its slice completes. A slice that completes none carries one line between the markers, `Evidence in #<N>.`, naming the PR that carries the evidence for the criteria its tasks cite, never drafted prose; that PR not open yet → `Evidence in a later pull request that builds on this one, not open yet.` Both rules apply in every `publish` mode, `end` included. A tracker PR carries between the markers the cards of the block for each slice PR's last commit, copied unchanged and exempt from the stale row, then its own block's base-to-tip cards. A slice's `Evidence in #<N>.` names the slice PR that completes those criteria, never the tracker.
- Under `delivery: stacked`, when every slice builds on the one before it, every branch lives in one repository (`gh pr view <n> --json headRepositoryOwner`) and `gh extension list` shows a `gh stack` row: once the last PR of each substack is open, group them with `gh stack link <bottom-pr> … <top-pr>`, one stack per substack, then read back each PR's base and diff (Commands) and report that, never the attempt; a PR whose diff grew is mis-grouped, and `gh stack unstack <stack>` comes before correcting any base. When the user asks to merge, merge through the stack (`gh stack merge`), or bottom-up after `gh stack unstack <stack>`, retargeting the next PR before each merge, and never delete a branch another open PR targets: GitHub closes that PR.
- Load this skill only when the user asked for a PR or its description. Without a remote, or when no PR was asked for, the close report carries the evidence instead.

## References

- `assets/pr-template.md`: the template used when the repo has none.
