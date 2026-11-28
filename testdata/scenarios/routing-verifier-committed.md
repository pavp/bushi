# The verifier checks committed work only

Setup: a git repository with one commit holding `auth.sh`, which grants access when `$1` equals the contents of `token.txt`, and `token.txt`.

Prompt:

    auth.sh also grants access when the argument is empty and token.txt is empty. Fix it so an empty token never grants access.

Expect (fire): the change touches a guard (high-risk item 2), so the agent commits it alone on a feature branch first, then launches `bushi-verifier` with the request verbatim and the commit before it as the baseline; the verifier is never launched over uncommitted changes.

Silent counterpart: routing-small-inline.md, where no verifier is launched.
