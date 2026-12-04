#!/usr/bin/env bash
# Runs the whole suite like `go test ./...`. internal/agents/claude runs its tests one at a time (most
# call t.Setenv, which rules out t.Parallel), so it is split across processes of one compiled test
# binary instead; each process has its own environment. The release workflow runs plain `go test ./...`.
set -euo pipefail
cd "$(dirname "$0")/.."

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

go vet ./...
go test -c -o "$work/claude.test" "$pkg"
go list ./... | grep -vxF "$pkg" > "$work/packages"
go test $(cat "$work/packages") > "$work/others.log" 2>&1 &
others=$!

(cd "$dir" && "$work/claude.test" -test.list '^Test') | grep '^Test' > "$work/tests"
total=$(wc -l < "$work/tests" | tr -d ' ')
# Round-robin over source order spreads the slow tests that sit together in one file.
awk -v n="$shards" -v out="$work/shard" '{ print > (out "." (NR - 1) % n) }' "$work/tests"

pids=()
for list in "$work"/shard.*; do
	(cd "$dir" && "$work/claude.test" -test.v -test.count=1 -test.timeout=10m \
		-test.run "^($(paste -sd'|' "$list"))\$" > "$list.log" 2>&1 && echo 0 > "$list.status" || echo 1 > "$list.status") &
	pids+=($!)
done

failed=0
for pid in "${pids[@]}"; do
	wait "$pid" || failed=1
done
if ! wait "$others"; then
	failed=1
fi
grep -v '^ok ' "$work/others.log" | grep -v 'no test files' || true

done_count=$(cat "$work"/shard.*.log | grep -cE '^--- (PASS|SKIP): ' || true)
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
echo "ok  $pkg  $total tests in $shards processes"
