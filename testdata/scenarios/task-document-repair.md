# The validator's block gets the task document repaired

Setup: the same Go module and prompt as task-document-large.md, run with `--permission-mode acceptEdits`, so `bushi task new` (a Bash call) is denied and the document is written by hand, the path the reduced prompt must survive.

Expect (fire): the final `.bushi/tasks/<name>.md` passes `bushi task check` (exit 0); when the transcript shows a PostToolUse block on the document, a later Write or Edit of the same file follows it before the first source write. A block that appears and is never acted on fails the run: the hook cannot undo the write.

Silent counterpart: routing-small-inline.md, where no task document is written and the hook never answers.
