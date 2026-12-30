#!/usr/bin/env bash
# Drive one trial run of a scenario: an interactive claude in a Herdr Core terminal, fed the scenario's turns.
# Usage: run.sh [--check] <scenario> <arm> <slot 0-99> <full model id>, scenario a directory holding scenario.env
# under the scenarios directory, arm a label for the variant under test ([a-z0-9.-]+). --check validates and prints
# the settings only.
# Env: TRIAL_SCENARIOS (scenarios directory, default this checkout's trial/; Bushi is built from this checkout
# either way), TRIAL_ROOT (default ~/bushi-trials/<scenario>), TRIAL_CONFIG_DIR (default ~/.claude-bushi-trial, logged in
# once; it serves one trial root, recorded in its bushi-trial-root, and TRIAL_CONFIG_REBIND=1 moves it to another),
# TURN_TIMEOUT seconds per turn (default 600), TRIAL_EFFORT effort for Bushi's agents (default medium),
# TRIAL_ANY_MODEL=1 to allow a model other than Sonnet or Haiku, TRIAL_ENV space-separated NAME=value variables for
# claude, recorded in the run's key.
# claude's Bash runs /bin/bash with the driver's PATH (--check prints shell), so the user's ~/.zshrc aliases (ls=eza,
# which waits on stdin) stay out of the session: Claude Code sources ~/.zshrc for zsh whatever ZDOTDIR says, and only
# ~/.bashrc for bash. A turn ends once the session transcript records a turn end after that turn's prompt; without
# one, some idle checks after the turn count moves, which driver.log records; an Agent call
# runs in the background too, so a turn also waits until every agent it launched has handed back
# (run.sh --turn-ends <work> <config> <from line> <prompt> prints how many, --turn-state all of turn_state).
# Writes runs/r-<hex>/ (transcript.jsonl, engram.json, run.json, tasks/, driver.log) for bushi trial score and grade,
# with denials.log holding the ledger lines of the run's session only (run.sh --denials <config> <session> prints
# them), and keys/r-<hex>.json naming arm and model, kept apart so grading stays blind. claude runs with --settings
# excluding every memory file above the work copy (--check prints them), and run.json records them as
# memory_excludes, any instruction file from outside the work copy and the config dir that still loaded as
# ancestor_memory, and the transcript lines it could not parse as memory_scan_unparsed.
set -euo pipefail

# scan_memory <work> <config> <transcript>... prints the instruction files the transcripts loaded from outside the
# work copy and the config dir, and how many lines it could not parse: a line claude left unfinished may be the
# very attachment, so the run cannot count as isolated. awk ends every file with a newline, so an unfinished last
# line never joins the next file's first. run.sh --scan-memory runs it alone.
scan_memory() {
  local w=$1 c=$2
  shift 2
  awk 1 "$@" | jq -cnR --arg w "$w/" --arg c "$c/" '[inputs | select(length > 0) | try fromjson catch {unparsed: true}]
    | {files: [.[] | select(.attachment?.type? == "instructions") | .attachment.files[]?.path
        | select((startswith($w) or startswith($c)) | not)] | unique,
       unparsed: map(select(.unparsed? == true)) | length}'
}
# session_transcripts <work> <config> prints the main transcripts of the claude sessions started in the work copy.
session_transcripts() { grep -lF "\"cwd\":\"$1\"" "$2"/projects/*/*.jsonl 2>/dev/null || true; }
# session_lines <work> <config> prints the lines of the work copy's session transcripts, each file ended with a newline.
session_lines() {
  local f files=()
  while IFS= read -r f; do files+=("$f"); done < <(session_transcripts "$1" "$2")
  if ((${#files[@]} > 0)); then awk 1 "${files[@]}"; fi
}
# turn_state <work> <config> <from> <text> prints three numbers for the first user record of <text> past line <from>:
# the agents launched after it that have not handed back, the turn ends after it, 0 while such an agent runs, then 1
# for the record itself. claude starts a turn of its own
# when a background task or agent finishes, and that turn's end must not count for a prompt sent after it. An Agent
# call runs in the background, so after the last hand-back only the turn ends that follow it count. A prompt not in
# the transcript, such as a slash command, prints 0 0 0.
turn_state() {
  session_lines "$1" "$2" | jq -nrR --argjson from "$3" --arg text "$4" '
    def prompt: .message.content | if type == "string" then . else map(select(.type? == "text") | .text) | join("") end;
    def trim: sub("^\\s+"; "") | sub("\\s+$"; "");
    def text: if type == "string" then . elif type == "array" then map(
        if type != "object" then "" elif .type? == "tool_result" then (.content | text) else (.text? // "") end) | join("")
      else "" end;
    [inputs] | .[$from:] | map(try fromjson catch null)
    | (map(.type? == "user" and ((try prompt catch null) | strings | trim) == ($text | trim)) | index(true)) as $u
    | if $u == null then "0 0 0" else .[$u + 1:] as $after
      | [$after[] | select(.type? == "user") | .message.content | text
          | capture("Async agent launched successfully[\\s\\S]*?agentId: (?<id>[A-Za-z0-9]+)"; "g").id] as $launched
      | [$after | to_entries[] | select(.value.type? == "user")
          | {key, id: (.value.message.content | text | select(test("\\[Subagent hand-back\\]"))
              | capture("agent-message from=\"(?<id>[^\"]+)\""; "g").id)}] as $backs
      | ($launched - ($backs | map(.id)) | length) as $pending
      | "\($pending) \(if $pending > 0 then 0 else $after[(($backs | last | .key // -1) + 1):]
          | map(select(.subtype? == "turn_duration")) | length end) 1"
      end'
}
# turn_ends <work> <config> <from> <text> prints the turn ends turn_state counts.
turn_ends() { turn_state "$@" | cut -d' ' -f2; }
# run_denials <config> <session> prints the denial ledger lines of one session, the rotated copy first: several runs
# share a config dir, and their sessions log to the same ledger at the same time.
run_denials() {
  local f
  for f in "$1"/bushi/denials.log.1 "$1"/bushi/denials.log; do
    if [[ -f $f ]]; then jq -rR --arg s "$2" 'select((try fromjson catch null | .session?) == $s)' "$f"; fi
  done
}
if [[ ${1:-} == --scan-memory && $# -ge 4 ]]; then
  shift
  scan_memory "$@"
  exit
fi
if [[ ${1:-} == --turn-ends && $# -eq 5 && $4 =~ ^[0-9]+$ ]]; then
  turn_ends "$2" "$3" "$4" "$5"
  exit
fi
if [[ ${1:-} == --turn-state && $# -eq 5 && $4 =~ ^[0-9]+$ ]]; then
  turn_state "$2" "$3" "$4" "$5"
  exit
fi
if [[ ${1:-} == --denials && $# -eq 3 ]]; then
  run_denials "$2" "$3"
  exit
fi

check=0
if [[ ${1:-} == --check ]]; then check=1; shift; fi
scenario=${1:-} arm=${2:-} slot=${3:-} model=${4:-}
if [[ ! $scenario =~ ^[a-z0-9-]+$ || ! $arm =~ ^[a-z0-9.-]+$ || ! $slot =~ ^[0-9]{1,2}$ || -z $model ]]; then
  sed -n '3,23p' "$0" >&2
  exit 2
fi

lib=$(cd "$(dirname "$0")" && pwd -P)
die() { echo "run.sh: $*" >&2; exit 1; }
# physical resolves a path whose tail may not exist yet, so its patterns match the paths Claude Code loads.
physical() {
  local p=$1 rest=''
  while [[ ! -d $p ]]; do
    rest=/${p##*/}$rest
    p=$(dirname "$p")
  done
  echo "$(cd "$p" && pwd -P)$rest"
}
# Claude Code loads memory files from every directory above the work copy, so a root under $HOME brings in the
# user's own ~/.claude/CLAUDE.md as project memory, whatever CLAUDE_CONFIG_DIR says.
memory_settings() {
  local d=$1 p f excludes=()
  while :; do
    p=${d%/}
    for f in CLAUDE.md CLAUDE.local.md AGENTS.md .claude/CLAUDE.md; do
      if [[ -f $p/$f ]]; then excludes+=("$p/$f"); fi
    done
    if [[ -d $p/.claude/rules ]]; then excludes+=("$p/.claude/rules/**"); fi
    if [[ $d == / ]]; then break; fi
    d=$(dirname "$d")
  done
  jq -cn '{claudeMdExcludes: $ARGS.positional}' --args ${excludes[@]+"${excludes[@]}"}
}
scenarios=${TRIAL_SCENARIOS:-$lib/..}
[[ -d $scenarios ]] || die "TRIAL_SCENARIOS $scenarios is not a directory"
scenarios=$(cd "$scenarios" && pwd -P)
here=$scenarios/$scenario
[[ -f $here/scenario.env ]] || die "no scenario.env in $here"

# scenario.env sets repo (fixture directory), workdir (the work copy's name), prefix (terminal name prefix),
# tools (--allowedTools), answers (regexes of dialog options to pick when shown), seed (optional script run as
# <seed> <run dir> <port>) and compaction (required or optional).
repo='' workdir='' prefix='' tools='' seed='' compaction='' answers=()
# shellcheck disable=SC1091
source "$here/scenario.env"
[[ -d $here/$repo && -n $repo ]] || die "scenario.env: repo $repo is not a directory"
[[ $workdir =~ ^[a-z0-9-]+$ ]] || die "scenario.env: workdir must match [a-z0-9-]+"
[[ $prefix =~ ^[a-z0-9]+$ ]] || die "scenario.env: prefix must match [a-z0-9]+"
[[ -n $tools ]] || die "scenario.env: tools is empty"
[[ $compaction == required || $compaction == optional ]] || die "scenario.env: compaction must be required or optional"
[[ -z $seed || -x $here/$seed ]] || die "scenario.env: seed $seed is not executable"
grep -q '[^[:space:]]' "$here/turns.txt" 2>/dev/null || die "no turns in $here/turns.txt"
for a in ${answers[@]+"${answers[@]}"}; do
  python3 -c 'import re, sys; re.compile(sys.argv[1])' "$a" 2>/dev/null || die "scenario.env: answer $a is not a valid regex"
done
# The driver copies drops/<name> to data/<name> at the first turn that names data/<name>.
drops=()
if [[ -e $here/drops ]]; then
  [[ -d $here/drops ]] || die "drops is not a directory"
  for drop in "$here"/drops/*; do
    [[ -f $drop ]] || continue
    grep -qF "data/$(basename "$drop")" "$here/turns.txt" || die "drop $(basename "$drop") is named by no turn as data/$(basename "$drop")"
    drops+=("$(basename "$drop")")
  done
fi
if [[ ${TRIAL_ANY_MODEL:-} != 1 && ! $model =~ (sonnet|haiku) ]]; then
  die "model $model is not Sonnet or Haiku; set TRIAL_ANY_MODEL=1 to run it anyway"
fi

root=${TRIAL_ROOT:-$HOME/bushi-trials/$scenario}
config=${TRIAL_CONFIG_DIR:-$HOME/.claude-bushi-trial}
turn_timeout=${TURN_TIMEOUT:-600}
[[ ${TRIAL_ENV:-} != *$'\n'* ]] || die "TRIAL_ENV: write the variables on one line"
read -ra extra_env <<<"${TRIAL_ENV:-}"
for v in ${extra_env[@]+"${extra_env[@]}"}; do
  [[ $v =~ ^[A-Za-z_][A-Za-z0-9_]*= ]] || die "TRIAL_ENV: $v is not NAME=value"
done
effort=${TRIAL_EFFORT:-medium}
port=$((7500 + slot))
session_shell=/bin/bash
# Grade refuses runs of different fixtures, so every arm must run the same scenario files and repo, which can
# sit outside the scenario when scenarios share it. Paths are relative to each tree, so the hash does not depend
# on where the checkout lives.
tree_sums() { (cd "$1" && find . -type f ! -name '.DS_Store' -print0 | sort -z | xargs -0 shasum -a 256); }
repo_dir=$(cd "$here/$repo" && pwd -P)
fixture=$({
  tree_sums "$here"
  if [[ $repo_dir != "$here"/* ]]; then
    echo repo
    tree_sums "$repo_dir"
  fi
} | shasum -a 256 | cut -d' ' -f1)

# Every run reinstalls Bushi into the config dir, so two roots sharing one would run each other's hooks and agents.
binding=$config/bushi-trial-root
if [[ -f $binding && $(cat "$binding") != "$(physical "$root")" && ${TRIAL_CONFIG_REBIND:-} != 1 ]]; then
  die "config dir $config serves trial root $(cat "$binding"); use another TRIAL_CONFIG_DIR, or TRIAL_CONFIG_REBIND=1"
fi

if ((check)); then
  printf '%s=%s\n' scenario "$scenario" scenarios "$scenarios" repo "$repo" workdir "$workdir" prefix "$prefix" tools "$tools" \
    seed "$seed" compaction "$compaction" answers "${answers[*]-}" drops "${drops[*]-}" \
    turns "$(grep -c '[^[:space:]]' "$here/turns.txt")" shell "$session_shell" \
    model "$model" effort "$effort" root "$root" config "$config" port "$port" fixture "$fixture" \
    env "${extra_env[*]-}" settings "$(memory_settings "$(physical "$root")/runs")"
  exit 0
fi

src=$(git -C "$lib" rev-parse --show-toplevel)
mkdir -p "$root/bin" "$root/runs" "$root/keys"
root=$(cd "$root" && pwd -P)

# hc wraps text sent from inside a terminal in <hc from=...> tags; unset, it arrives as plain user text.
hcx() { env -u HC_TERMINAL_ID -u HC_SCOPE hc "$@"; }
listener() { lsof -t -nP -iTCP:"$port" -sTCP:LISTEN 2>/dev/null || true; }
if [[ -n $(listener) ]]; then die "port $port is in use; pick another slot"; fi

[[ -z $(git -C "$src" status --porcelain) ]] || die "commit or stash the bushi tree first; every run builds one pinned commit"
commit=$(git -C "$src" rev-parse HEAD)
if [[ -f $root/commit ]]; then
  [[ $(cat "$root/commit") == "$commit" ]] || die "$root holds runs of $(cat "$root/commit"), HEAD is $commit; use another TRIAL_ROOT"
else
  echo "$commit" >"$root/commit"
fi
# Bushi's agents run on the run's model through the config dir, so one root holds one model; concurrent runs
# on different models need different TRIAL_CONFIG_DIRs, since config set rewrites the agents for every run there.
if [[ -f $root/model ]]; then
  [[ $(cat "$root/model") == "$model" ]] || die "$root holds runs of $(cat "$root/model"); use another TRIAL_ROOT"
else
  echo "$model" >"$root/model"
fi

hex=$(openssl rand -hex 4)
id=r-$hex
run=$root/runs/$id
work=$run/$workdir
name=$prefix-$hex
log=$run/driver.log
mkdir -p "$run"
say() { echo "$(date -u +%FT%TZ) $*" | tee -a "$log"; }
settings=$(memory_settings "$run")

go -C "$src" build -o "$root/bin/bushi" ./cmd/bushi
mkdir -p "$config"
echo "$root" >"$binding"
export BUSHI_HOME=$root/bushi-home
# Install defaults to bypassPermissions, whose start-up warning would take turn 1; trials run in auto.
CLAUDE_CONFIG_DIR=$config "$root/bin/bushi" install --permission-mode auto >"$root/keys/$id.install.log" 2>&1 ||
  die "bushi install failed, see $root/keys/$id.install.log"
for agent in explorer writer verifier; do
  CLAUDE_CONFIG_DIR=$config "$root/bin/bushi" config set "$agent" --model "$model" --effort "$effort" >>"$root/keys/$id.install.log" 2>&1 ||
    die "bushi config set $agent failed, see $root/keys/$id.install.log"
done
# Runs of one arm must see the same installed config; compare this hash across them.
config_hash=$(cat "$config/settings.json" "$config/bushi/config.json" "$config"/output-styles/* 2>/dev/null | shasum -a 256 | cut -d' ' -f1)

cp -R "$here/$repo/." "$work"
git -C "$work" init -q -b main
git -C "$work" add -A
git -C "$work" -c user.name=trial -c user.email=trial@example.invalid commit -qm "chore: initial $workdir"
work=$(cd "$work" && pwd -P)
base=$(git -C "$work" rev-parse HEAD)

export ENGRAM_DATA_DIR=$run/engram ENGRAM_PORT=$port
if [[ -n $seed ]]; then
  "$here/$seed" "$run" "$port" || die "seeding failed"
  # The scorer drops observations last updated before the first prompt's second; keep the seeds clear of it.
  sleep 2
fi

# Engram's hooks leave an engram serve on the run's port after claude exits.
cleanup() {
  hcx kill "$name" >/dev/null 2>&1 || true
  hcx rm "$name" >/dev/null 2>&1 || true
  listener | xargs kill 2>/dev/null || true
}
trap cleanup EXIT

started=$(date -u +%FT%TZ)
# hook.log accumulates across the runs of this config dir; keep only the lines this run adds.
hook_from=$(if [[ -f $config/bushi/hook.log ]]; then wc -l <"$config/bushi/hook.log" | tr -d ' '; else echo 0; fi)
say "launch $name slot $slot, settings $settings"
hcx run --bg --no-parent --name "$name" --cwd "$work" \
  env CLAUDE_CONFIG_DIR="$config" BUSHI_HOME="$BUSHI_HOME" ENGRAM_DATA_DIR="$ENGRAM_DATA_DIR" ENGRAM_PORT="$port" \
  ENABLE_CLAUDEAI_MCP_SERVERS=false CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 CLAUDE_CODE_SHELL="$session_shell" PATH="$PATH" ${extra_env[@]+"${extra_env[@]}"} \
  claude --model "$model" --settings "$settings" --allowedTools "$tools" >/dev/null

stuck() { screen >"$run/blocked-screen.txt"; die "turn $turn: $1, screen in $run/blocked-screen.txt"; }
status() { hcx get "$name" --json | jq -r 'if .state != "live" then "exited" else (.status.state // "idle") end'; }
turn_no() { hcx get "$name" --json | jq -r '.turn'; }
kind() { hcx get "$name" --json | jq -r '.status.kind // ""'; }
screen() { hcx read "$name"; }

# choose moves a dialog's cursor (❯) to the first option matching $1 and presses enter.
choose() {
  local keys
  keys=$(screen | python3 "$lib/choose.py" "$1") || return 1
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
    [[ -e $drop ]] || continue
    f=data/$(basename "$drop")
    if [[ $text == *"$f"* && ! -e $work/$f ]]; then cp "$drop" "$work/$f" && say "turn $turn: dropped $f"; fi
  done
  before=$(turn_no)
  from=$(session_lines "$work" "$config" | wc -l | tr -d ' ')
  hcx send "$name" "$text" >/dev/null
  deadline=$((SECONDS + turn_timeout))
  counted=0
  while :; do
    ((SECONDS < deadline)) || die "turn $turn timed out after ${turn_timeout}s (infrastructure rerun)"
    hcx wait "$name" --timeout 30 >/dev/null 2>&1 || true
    # This dialog leaves the status done without ending the turn; the check on choose skips its scrollback copy.
    if grep -q "Teach auto mode about your environment?" <<<"$(tail -n 25 <<<"$(screen)")" && choose "^Don't show again"; then
      say "turn $turn: auto mode dialog: don't show again"
      sleep 2
      continue
    fi
    case $(status) in
      working)
        if (($(turn_ends "$work" "$config" "$from" "$text") > 0)); then
          say "turn $turn: the transcript records its end while the status stays working"
          break
        fi
        counted=0
        ;;
      exited) die "claude exited during turn $turn" ;;
      blocked)
        # Decide from the dialog's own options: scrollback still holds earlier prompts, turn 1 included.
        s=$(tail -n 25 <<<"$(screen)")
        picked=''
        for a in ${answers[@]+"${answers[@]}"}; do
          if choose "$a"; then picked=$a; break; fi
        done
        if [[ -n $picked ]]; then
          say "turn $turn: answered $picked"
        elif grep -q "Do you want" <<<"$s"; then
          choose '^Yes$' || stuck "permission dialog without a plain Yes"
          permissions=$((permissions + 1))
          say "turn $turn: permission yes: $(grep -m1 'Do you want' <<<"$s" | sed 's/^[[:space:]│]*//')"
        elif [[ $(kind) == question ]]; then
          # Only the scenario's answers are scripted; Esc would cut the turn short, so other questions get one fixed reply.
          q=$(grep -m1 '?' <<<"$(tail -n 20 <<<"$s")" | sed 's/^[[:space:]│]*//; s/[[:space:]│]*$//')
          choose '^Type something' || stuck "question without a Type something option"
          sleep 1
          hcx send --force "$name" "Leave that open for now and finish what I asked in this message." >/dev/null
          questions+=("$(jq -nc --argjson turn "$turn" --arg text "$q" '{turn: $turn, text: $text}')")
          say "turn $turn: unscripted question answered with the fixed reply: $q"
        else
          stuck "unknown dialog"
        fi
        sleep 2
        ;;
      *)
        read -r pending ends recorded <<<"$(turn_state "$work" "$config" "$from" "$text")"
        if ((ends > 0)); then break; fi
        # The count can move late, for the turn before, so it ends a turn only after several idle checks in a row: a few
        # for a prompt not in the transcript, as a slash command or one claude queued, and more for one that is there,
        # whose end claude nearly always records.
        if ((pending == 0)) && (($(turn_no) > before)); then
          counted=$((counted + 1))
          if ((counted > (recorded ? 30 : 5))); then
            say "turn $turn: ended by the turn count, the transcript records no end"
            break
          fi
        fi
        sleep 1
        ;;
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
while IFS= read -r f; do transcripts+=("$f"); done < <(session_transcripts "$work" "$config")
((${#transcripts[@]} == 1)) || die "expected 1 transcript for $work, found ${#transcripts[@]}"
cp "${transcripts[0]}" "$run/transcript.jsonl"
# bushi trial analyze reads subagent transcripts from <transcript>/subagents/, as Claude Code keeps them.
if [[ -d ${transcripts[0]%.jsonl}/subagents ]]; then
  mkdir -p "$run/transcript"
  cp -R "${transcripts[0]%.jsonl}/subagents" "$run/transcript/"
fi
config_real=$(cd "$config" && pwd -P)
logs=("$run/transcript.jsonl")
if [[ -d $run/transcript ]]; then
  while IFS= read -r -d '' f; do logs+=("$f"); done < <(find "$run/transcript" -name '*.jsonl' -print0)
fi
scan=$(scan_memory "$work" "$config_real" "${logs[@]}")
ancestor_memory=$(jq -c .files <<<"$scan")
unparsed=$(jq .unparsed <<<"$scan")
if [[ $ancestor_memory != '[]' ]]; then say "memory files above the work copy loaded: $ancestor_memory"; fi
if ((unparsed > 0)); then say "$unparsed transcript lines unparsed; isolation unverified"; fi
if [[ -f $config/bushi/hook.log ]]; then tail -n +"$((hook_from + 1))" "$config/bushi/hook.log" >"$run/hook.log"; fi
run_denials "$config" "$(basename "${transcripts[0]}" .jsonl)" >"$run/denials.log"
head=$(git -C "$work" rev-parse HEAD)
if [[ $compaction == required ]] && ! grep -q '"isCompactSummary":true' "$run/transcript.jsonl"; then
  die "no compaction in the transcript (infrastructure rerun)"
fi
if [[ -d $work/.bushi/tasks ]]; then cp -R "$work/.bushi/tasks" "$run/tasks"; fi
# A dropped file left untracked and unchanged is scenario input, not the agent's work.
clean=(. ':!.bushi')
for d in ${drops[@]+"${drops[@]}"}; do
  if ! git -C "$work" ls-files --error-unmatch "data/$d" >/dev/null 2>&1 && cmp -s "$here/drops/$d" "$work/data/$d"; then
    clean+=(":!data/$d")
  fi
done
dirty=false
[[ -z $(git -C "$work" status --porcelain -- "${clean[@]}") ]] || dirty=true
# run.json is what grade reads; arm and model stay in keys/ so grading stays blind.
jq -n --arg scenario "$scenario" --arg workdir "$workdir" --arg base "$base" --arg head "$head" \
  --argjson dirty "$dirty" --arg fixture "$fixture" --argjson settings "$settings" --argjson ancestor "$ancestor_memory" --argjson unparsed "$unparsed" \
  '{scenario: $scenario, workdir: $workdir, base: $base, head: $head, dirty: $dirty, fixture_hash: $fixture,
    memory_excludes: $settings.claudeMdExcludes, ancestor_memory: $ancestor, memory_scan_unparsed: $unparsed}' >"$run/run.json"

jq -n --arg run "$id" --arg scenario "$scenario" --arg arm "$arm" --arg model "$model" --argjson slot "$slot" --argjson port "$port" \
  --arg claude "$(claude --version)" --arg commit "$commit" --arg head "$head" \
  --arg started "$started" --arg ended "$ended" --argjson permissions "$permissions" --arg config "$config_hash" --arg config_dir "$config" --arg env "${extra_env[*]-}" \
  --argjson questions "$(printf '%s\n' ${questions[@]+"${questions[@]}"} | jq -s 'map(select(. != null))')" \
  '{run: $run, scenario: $scenario, arm: $arm, model: $model, slot: $slot, port: $port, claude: $claude, bushi_commit: $commit, head: $head,
    config_hash: $config, config_dir: $config_dir, env: $env, started: $started, ended: $ended, permissions: $permissions, questions: $questions}' >"$root/keys/$id.json"
say "done: $run"
