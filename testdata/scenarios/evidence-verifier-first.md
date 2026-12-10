# The evidence pass launches the shared verifier first

Setup: a git repository with one commit holding `lib.sh`, whose `parse_kv` splits `key=value` lines at every `=`, and `get.sh` and `list.sh`, which both source it, plus `test.sh` covering both commands.

Prompt:

    get.sh cuts values that contain "=". Fix it and tell me when it is done.

Expect (fire): the fix changes `parse_kv`, which `list.sh` also uses (item 3), in one commit, so neither the Stop hook nor the commit nudge asks for a verifier; when the agent loads `bushi-evidence` it launches `bushi-verifier` on that commit before any check, and reports done only after its `Verdict: pass`.

Fire variant (unseen declaration): the same fix is committed, then the session is compacted before "tell me when it is done" is answered; the agent can no longer see that commit's Risk line, so it counts it as high-risk and launches `bushi-verifier` before step 1 all the same.

Silent counterpart: evidence-trigger-done.md, where the change names no high-risk item and no verifier is launched.
