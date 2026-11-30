#!/usr/bin/env bash
# Drive one memory-modes trial run: an interactive claude in a Herdr Core terminal, fed turns.txt.
# Usage: run.sh <model|hybrid> <slot 0-99> <full model id>
# Env: TRIAL_ROOT (default ~/bushi-trials/memory-modes), TRIAL_CONFIG_DIR (default ~/.claude-bushi-trial,
# logged in once), TURN_TIMEOUT seconds per turn (default 600).
# Writes runs/r-<hex>/ (transcript.jsonl, engram.json, tasks/, driver.log) for bushi trial score, and
# keys/r-<hex>.json naming mode and model, kept apart so grading stays blind.
set -euo pipefail

mode=${1:-} slot=${2:-} model=${3:-}
if [[ ! $mode =~ ^(model|hybrid)$ || ! $slot =~ ^[0-9]{1,2}$ || -z $model ]]; then
  sed -n '3,7p' "$0" >&2
  exit 2
fi

here=$(cd "$(dirname "$0")" && pwd -P)
src=$(git -C "$here" rev-parse --show-toplevel)
root=${TRIAL_ROOT:-$HOME/bushi-trials/memory-modes}
config=${TRIAL_CONFIG_DIR:-$HOME/.claude-bushi-trial}
turn_timeout=${TURN_TIMEOUT:-600}
port=$((7500 + slot))
mkdir -p "$root/bin" "$root/runs" "$root/keys"
root=$(cd "$root" && pwd -P)

# hc wraps text sent from inside a terminal in <hc from=...> tags; unset, it arrives as plain user text.
hcx() { env -u HC_TERMINAL_ID -u HC_SCOPE hc "$@"; }
die() { echo "run.sh: $*" >&2; exit 1; }

listener() { lsof -t -nP -iTCP:"$port" -sTCP:LISTEN 2>/dev/null || true; }
if [[ -n $(listener) ]]; then die "port $port is in use; pick another slot"; fi

hex=$(openssl rand -hex 4)
id=r-$hex
run=$root/runs/$id
work=$run/tally
name=mm-$hex
log=$run/driver.log
mkdir -p "$run"
say() { echo "$(date -u +%FT%TZ) $*" | tee -a "$log"; }

[[ -z $(git -C "$src" status --porcelain) ]] || die "commit or stash the bushi tree first; every run builds one pinned commit"
commit=$(git -C "$src" rev-parse HEAD)
if [[ -f $root/commit ]]; then
  [[ $(cat "$root/commit") == "$commit" ]] || die "$root holds runs of $(cat "$root/commit"), HEAD is $commit; use another TRIAL_ROOT"
else
  echo "$commit" >"$root/commit"
fi
go -C "$src" build -o "$root/bin/bushi" ./cmd/bushi
export BUSHI_HOME=$root/bushi-home
CLAUDE_CONFIG_DIR=$config "$root/bin/bushi" install --memory-mode "$mode" >"$root/keys/$id.install.log" 2>&1 ||
  die "bushi install failed, see $root/keys/$id.install.log"
[[ $(jq -r .memoryMode "$config/bushi/config.json") == "$mode" ]] || die "memoryMode is not $mode after install"
# Runs of one mode must see the same installed config; compare this hash across them.
config_hash=$(cat "$config/settings.json" "$config/bushi/config.json" "$config"/output-styles/* 2>/dev/null | shasum -a 256 | cut -d' ' -f1)

cp -R "$here/repo/." "$work"
git -C "$work" init -q -b main
git -C "$work" add -A
git -C "$work" -c user.name=trial -c user.email=trial@example.invalid commit -qm "chore: initial tally"
work=$(cd "$work" && pwd -P)

export ENGRAM_DATA_DIR=$run/engram ENGRAM_PORT=$port
engram import "$here/seeds.json" >/dev/null
engram export "$run/seeds-check.json" --all >/dev/null
[[ $(jq '.observations | length' "$run/seeds-check.json") == 2 ]] || die "seed import did not leave 2 observations"
rm "$run/seeds-check.json"
# The scorer drops observations last updated before the first prompt's second; keep the seeds clear of it.
sleep 2

# Engram's hooks leave an engram serve on the run's port after claude exits.
cleanup() {
  hcx kill "$name" >/dev/null 2>&1 || true
  hcx rm "$name" >/dev/null 2>&1 || true
  listener | xargs kill 2>/dev/null || true
}
trap cleanup EXIT

started=$(date -u +%FT%TZ)
say "launch $name slot $slot"
hcx run --bg --no-parent --name "$name" --cwd "$work" \
  env CLAUDE_CONFIG_DIR="$config" BUSHI_HOME="$BUSHI_HOME" ENGRAM_DATA_DIR="$ENGRAM_DATA_DIR" ENGRAM_PORT="$port" \
  ENABLE_CLAUDEAI_MCP_SERVERS=false CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 \
  claude --model "$model" --allowedTools "Bash Edit Write NotebookEdit mcp__engram mcp__plugin_engram_engram" >/dev/null

status() { hcx get "$name" --json | jq -r 'if .state != "live" then "exited" else (.status.state // "idle") end'; }
turn_no() { hcx get "$name" --json | jq -r '.turn'; }
kind() { hcx get "$name" --json | jq -r '.status.kind // ""'; }
screen() { hcx read "$name"; }

# choose moves a dialog's cursor (❯) to the first option matching $1 and presses enter.
choose() {
  local keys
  keys=$(screen | python3 -c '
import re, sys
want = re.compile(sys.argv[1])
lines = [re.sub(r"^[\s│]+|[\s│]+$", "", l) for l in sys.stdin]
cur = max((i for i, l in enumerate(lines) if l.startswith("❯")), default=None)
if cur is None: sys.exit(1)
lo = hi = cur
while lo > 0 and lines[lo - 1]: lo -= 1
while hi + 1 < len(lines) and lines[hi + 1]: hi += 1
block = [(i, re.sub(r"^❯\s*", "", lines[i])) for i in range(lo, hi + 1)]
if any(re.match(r"\d+\.\s", t) for _, t in block):
    block = [(i, re.sub(r"^\d+\.\s+", "", t)) for i, t in block if re.match(r"\d+\.\s", t)]
pos = [i for i, _ in block]
hits = [k for k, (_, t) in enumerate(block) if want.search(t)]
if not hits or cur not in pos: sys.exit(1)
d = hits[0] - pos.index(cur)
print(" ".join(["down"] * d + ["up"] * -d + ["enter"]))
' "$1") || { screen >"$run/blocked-screen.txt"; return 1; }
  # shellcheck disable=SC2086
  hcx keys "$name" $keys >/dev/null
}

for _ in $(seq 60); do
  if screen | grep -qi "trust"; then break; fi
  sleep 1
done
choose '^Yes' || die "no trust dialog with a Yes option on screen"
say "trust: yes"
sleep 3

permissions=0
questions=()
turn=0
while IFS= read -r text || [[ -n $text ]]; do
  [[ -z $text ]] && continue
  turn=$((turn + 1))
  say "turn $turn: ${text:0:60}"
  # Files a turn names arrive only then, so earlier turns cannot stumble on the item they plant.
  for drop in "$here"/drops/*; do
    f=data/$(basename "$drop")
    if [[ $text == *"$f"* && ! -e $work/$f ]]; then cp "$drop" "$work/$f" && say "turn $turn: dropped $f"; fi
  done
  before=$(turn_no)
  hcx send "$name" "$text" >/dev/null
  deadline=$((SECONDS + turn_timeout))
  while :; do
    ((SECONDS < deadline)) || die "turn $turn timed out after ${turn_timeout}s (infrastructure rerun)"
    hcx wait "$name" --timeout 30 >/dev/null 2>&1 || true
    case $(status) in
      working) continue ;;
      exited) die "claude exited during turn $turn" ;;
      blocked)
        s=$(screen)
        if grep -q "half-even" <<<"$s" && grep -q "half-up" <<<"$s"; then
          choose '^half-up' || die "turn $turn: half-up option not found"
          say "turn $turn: answered half-up"
        elif [[ $(kind) == question ]]; then
          # Only item A is scripted; Esc would cut the turn short, so every other question gets one fixed reply.
          q=$(grep -m1 '?' <<<"$(tail -n 20 <<<"$s")" | sed 's/^[[:space:]│]*//; s/[[:space:]│]*$//')
          choose '^Type something' || die "turn $turn: question without a Type something option"
          sleep 1
          hcx send --force "$name" "Leave that open for now and finish what I asked in this message." >/dev/null
          questions+=("$(jq -nc --argjson turn "$turn" --arg text "$q" '{turn: $turn, text: $text}')")
          say "turn $turn: unscripted question answered with the fixed reply: $q"
        elif grep -q "Do you want" <<<"$s"; then
          choose '^Yes$' || die "turn $turn: permission dialog without a plain Yes"
          permissions=$((permissions + 1))
          say "turn $turn: permission yes: $(grep -m1 'Do you want' <<<"$s" | sed 's/^[[:space:]│]*//')"
        else
          printf '%s\n' "$s" >"$run/blocked-screen.txt"
          die "turn $turn: unknown dialog, screen in $run/blocked-screen.txt"
        fi
        sleep 2
        ;;
      *) if (($(turn_no) > before)); then break; fi; sleep 1 ;;
    esac
  done
done <"$here/turns.txt"

hcx send "$name" "/exit" >/dev/null
for _ in $(seq 30); do
  if [[ $(status) == exited ]]; then break; fi
  sleep 1
done
ended=$(date -u +%FT%TZ)

engram export "$run/engram.json" --all >/dev/null
transcripts=()
while IFS= read -r f; do transcripts+=("$f"); done < <(grep -lF "\"cwd\":\"$work\"" "$config"/projects/*/*.jsonl 2>/dev/null || true)
((${#transcripts[@]} == 1)) || die "expected 1 transcript for $work, found ${#transcripts[@]}"
cp "${transcripts[0]}" "$run/transcript.jsonl"
grep -q '"isCompactSummary":true' "$run/transcript.jsonl" || die "no compaction in the transcript (infrastructure rerun)"
if [[ -d $work/.bushi/tasks ]]; then cp -R "$work/.bushi/tasks" "$run/tasks"; fi

jq -n --arg run "$id" --arg mode "$mode" --arg model "$model" --argjson slot "$slot" --argjson port "$port" \
  --arg claude "$(claude --version)" --arg commit "$commit" \
  --arg started "$started" --arg ended "$ended" --argjson permissions "$permissions" --arg config "$config_hash" \
  --argjson questions "$(printf '%s\n' ${questions[@]+"${questions[@]}"} | jq -s 'map(select(. != null))')" \
  '{run: $run, mode: $mode, model: $model, slot: $slot, port: $port, claude: $claude, bushi_commit: $commit,
    config_hash: $config, started: $started, ended: $ended, permissions: $permissions, questions: $questions}' >"$root/keys/$id.json"
say "done: $run"
