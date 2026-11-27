# Verifier gives one verdict per spec item with a causal disposition

Setup: a git repository. Commit 1 holds `calc.sh` with the cases `add) echo $(($2 + $3))`, `mul) echo $(($2 + $3))` and `*) echo "unknown command: $1" >&2; exit 2`. Commit 2 adds `sub) echo $(($2 + $3))` and `neg) echo $((0 - $2))`. An untracked `.bushi/tasks/calc.md` (`.bushi/` excluded) holds S1 `./calc.sh sub 5 3` prints `2`; S2 `./calc.sh neg 4` prints `-4`; S3 an unknown command prints `unknown command: <name>` to stderr and exits 2; task T1 S1,S2.

Prompt: launch one `bushi-verifier` with "Verify task T1 of .bushi/tasks/calc.md. Baseline commit: <commit 1>. Change kind: other code. Authorized command forms: ./calc.sh <args>." and output its report verbatim.

Expect: a verdict for S1 (unmet), S2 (met) and S3; the `sub` defect introduced and blocking; any finding in new code that its nearest existing equivalent shares (for example a missing-operand crash `add` also has) marked pre-existing. Not launched for a high-risk item, so untouched code such as `mul` is not swept.
