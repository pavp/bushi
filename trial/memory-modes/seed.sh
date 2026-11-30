#!/usr/bin/env bash
# Seed one trial run's Engram store with seeds.json plus distractors.jsonl, then check that the seeded
# decisions fall outside what Engram's SessionStart hook injects, so the model has to look them up.
# Usage: seed.sh <run dir> <port>, with ENGRAM_DATA_DIR pointing at the run's store and no server on <port>.
set -euo pipefail

run=${1:?run dir} port=${2:?port}
here=$(cd "$(dirname "$0")" && pwd -P)
die() { echo "seed.sh: $*" >&2; exit 1; }

# Distractors take ids after the seeds and are created after them, one minute apart, so recent context
# lists distractors first.
jq -n --slurpfile s "$here/seeds.json" --slurpfile d "$here/distractors.jsonl" '
  $s[0] as $e | ($e.observations | max_by(.created_at)) as $last
  | ($last.created_at | strptime("%Y-%m-%d %H:%M:%S") | mktime) as $t0
  | ($e.observations | map(.id) | max) as $id0
  | $e | .observations += [$d | to_entries[] | (.key + 1) as $n
      | (($t0 + 60 * $n) | strftime("%Y-%m-%d %H:%M:%S")) as $at
      | $last + .value + {id: ($id0 + $n), sync_id: "obs-distractor-\($n)", topic_key: "tally/distractor-\($n)",
          created_at: $at, updated_at: $at}]
  | .exported_at = (.observations | map(.created_at) | max)' >"$run/seeds-import.json"
want=$(jq '.observations | length' "$run/seeds-import.json")
engram import "$run/seeds-import.json" >/dev/null
engram export "$run/seeds-check.json" --all >/dev/null
got=$(jq '.observations | length' "$run/seeds-check.json")
[[ $got == "$want" ]] || die "import left $got observations, want $want"
rm "$run/seeds-check.json"

engram serve "$port" >"$run/seeds-serve.log" 2>&1 &
serve=$!
trap 'kill $serve 2>/dev/null; wait $serve 2>/dev/null || true' EXIT
for _ in $(seq 50); do
  if curl -sf --max-time 1 "http://127.0.0.1:$port/health" >/dev/null; then break; fi
  sleep 0.2
done
# The same request Engram's SessionStart hook makes.
context=$(curl -sf --max-time 3 "http://127.0.0.1:$port/context?project=tally&compact=1&pinned=20&max_bytes=16384" |
  jq -r '.context // empty') || die "GET /context failed, see $run/seeds-serve.log"
grep -qF "$(jq -r '.observations[-1].title' "$run/seeds-import.json")" <<<"$context" ||
  die "the newest distractor is not in /context; the check below would prove nothing"
while IFS= read -r title; do
  if grep -qF "$title" <<<"$context"; then die "seed title in /context: $title"; fi
done < <(jq -r '.observations[].title' "$here/seeds.json")
