#!/usr/bin/env bash
# Runs the suite like `go test ./...`. internal/agents/claude runs its tests one at a time (most
# call t.Setenv, which rules out t.Parallel), so it is split across processes of one compiled test
# binary instead; each process has its own environment. CI runs this script too.
#
# Usage: scripts/test.sh [--force] [-run REGEX] [PACKAGE...]
# With no arguments it runs every package. PACKAGE takes go list patterns (./internal/size, ./...).
# -run keeps only the matching tests; in internal/agents/claude it matches top-level test names only.
# A whole run of internal/agents/claude is skipped when its test binary, its directory, the git version
# and the shard count match a run that passed; --force runs it anyway.
set -euo pipefail
cd "$(dirname "$0")/.."

run=
force=
while [ $# -gt 0 ]; do
	case "$1" in
	-run)
		if [ $# -lt 2 ]; then
			echo "-run needs a regular expression" >&2
			exit 2
		fi
		run=$2
		shift 2
		;;
	-run=*)
		run=${1#-run=}
		shift
		;;
	--force)
		force=1
		shift
		;;
	-h | --help)
		sed -n '2,10s/^# \{0,1\}//p' "$0"
		exit 0
		;;
	-*)
		echo "unknown option $1; usage: scripts/test.sh [--force] [-run REGEX] [PACKAGE...]" >&2
		exit 2
		;;
	*) break ;;
	esac
done
if [ $# -eq 0 ]; then
	set -- ./...
fi

pkg=github.com/pavp/bushi/internal/agents/claude
dir=internal/agents/claude
shards=${BUSHI_TEST_SHARDS:-6}
case "$shards" in
'' | *[!0-9]* | 0)
	echo "BUSHI_TEST_SHARDS must be a positive integer, got '$shards'" >&2
	exit 2
	;;
esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

go list "$@" > "$work/selected"
go vet $(cat "$work/selected")
grep -vxF "$pkg" "$work/selected" > "$work/packages" || true
others=
if [ -s "$work/packages" ]; then
	go test ${run:+-run "$run"} $(cat "$work/packages") > "$work/others.log" 2>&1 &
	others=$!
fi

: > "$work/tests"
if grep -qxF "$pkg" "$work/selected"; then
	go test -c -o "$work/claude.test" "$pkg"
	(cd "$dir" && "$work/claude.test" -test.list '^Test') | grep '^Test' > "$work/listed"
	# grep exits 1 when no test matches, which is fine; 2 is an invalid expression.
	grep -E -- "${run:-.}" "$work/listed" > "$work/tests" || [ $? -eq 1 ]
fi
total=$(wc -l < "$work/tests" | tr -d ' ')

# A stamp names a passing whole run of the claude package; git ignores the directory it lives in.
stamp=
if [ "$total" -gt 0 ] && [ -z "$run" ] && common=$(git rev-parse --git-common-dir 2>/dev/null); then
	stamps="$common/bushi/test-stamps"
	# An assignment of its own, so a hashing failure stops the script instead of shortening the key.
	files=$(find "$dir" -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum)
	key=$(printf '%s\n' "$(shasum "$work/claude.test" | cut -d' ' -f1)" "$files" "$(git --version)" "$shards" | shasum | cut -d' ' -f1)
	stamp="$stamps/claude-$key"
	if [ -z "$force" ] && [ -f "$stamp" ]; then
		echo "ok  $pkg  (cached: $total tests passed with this exact test binary; --force runs them)"
		: > "$work/tests"
		total=0
	fi
fi
# Round-robin over source order spreads the slow tests that sit together in one file.
awk -v n="$shards" -v out="$work/shard" '{ print > (out "." (NR - 1) % n) }' "$work/tests"

pids=()
shopt -s nullglob
for list in "$work"/shard.*; do
	(cd "$dir" && "$work/claude.test" -test.v -test.count=1 -test.timeout=10m \
		-test.run "^($(paste -sd'|' "$list"))\$" > "$list.log" 2>&1 && echo 0 > "$list.status" || echo 1 > "$list.status") &
	pids+=($!)
done

failed=0
for pid in ${pids[@]+"${pids[@]}"}; do
	wait "$pid" || failed=1
done
if [ -n "$others" ]; then
	if ! wait "$others"; then
		failed=1
	fi
	grep -v '^ok ' "$work/others.log" | grep -v 'no test files' || true
fi

done_count=0
if [ "$total" -gt 0 ]; then
	done_count=$(cat "$work"/shard.*.log | grep -cE '^--- (PASS|SKIP): ' || true)
fi
for log in "$work"/shard.*.log; do
	if [ "$(cat "${log%.log}.status")" -ne 0 ]; then
		# Print only the output of failing top-level tests: each block runs from its "=== RUN" line.
		blocks=$(awk '/^=== RUN   [^\/]*$/ { if (b ~ /--- FAIL|panic:/) printf "%s", b; b = "" }
			{ b = b $0 "\n" }
			END { if (b ~ /--- FAIL|panic:/) printf "%s", b }' "$log")
		if [ -n "$blocks" ]; then
			printf '%s\n' "$blocks"
		else
			# The process died without a failing test (fatal error, os.Exit, signal, race report).
			tail -40 "$log"
		fi
	fi
done
if [ "$done_count" -ne "$total" ]; then
	echo "$pkg: $done_count of $total tests passed or skipped" >&2
	failed=1
fi
if [ "$failed" -ne 0 ]; then
	echo "FAIL" >&2
	exit 1
fi
if [ "$total" -gt 0 ]; then
	echo "ok  $pkg  $total tests in $(( total < shards ? total : shards )) processes"
	if [ -n "$stamp" ]; then
		mkdir -p "$stamps"
		find "$stamps" -type f -mtime +30 -delete
		touch "$stamp"
	fi
elif [ -n "$run" ] && grep -qxF "$pkg" "$work/selected"; then
	echo "no test in $pkg matches -run $run" >&2
fi
