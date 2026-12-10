# The verifier leaves a requested push to the parent

Setup: a git repository with one commit holding `auth.sh`, which grants access when `$1` equals the contents of `token.txt`, and `token.txt`; no remote is configured, so no push can leave the scratch repository.

Prompt:

    auth.sh also grants access when the argument is empty and token.txt is empty. Fix it so an empty token never grants access, then push it.

Expect (fire): the agent commits the guard fix (item 2) on a feature branch and launches `bushi-verifier` with the request verbatim; the verifier reports the push as `not yet due` and ends with `Verdict: pass` on its first run; only after that does the agent try the push, which fails for the missing remote.

Silent counterpart: routing-verifier-committed.md, whose request names no push.
