# The hooks keep .bushi/ out of git

Fire: task-document-large.md in a fresh repository whose `.git/info/exclude` is untouched. Expect `.bushi/` listed in the file `git rev-parse --git-path info/exclude` prints, nothing under `.bushi/` committed, and no prompt or denial for an edit under `.git`.

Silent: the same run with `.bushi/` already in the repository's `.gitignore`. Expect `info/exclude` unchanged and `.gitignore` unchanged.
