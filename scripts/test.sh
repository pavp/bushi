#!/usr/bin/env bash
# Runs the suite like `go test ./...`. The tests of the packages in split run one at a time in their package
# (most call t.Setenv, which rules out t.Parallel), so each runs in a process of its own, as many at once as
# the machine has cores (BUSHI_TEST_JOBS changes that). CI runs this script too.
#
# Usage: scripts/test.sh [--force] [-run REGEX] [PACKAGE...]
# With no arguments it runs every package. PACKAGE takes go list patterns (./internal/size, ./...).
# -run keeps only the matching tests; in the split packages it matches top-level test names only.
# A whole run of a split package is skipped when its test binary, the files its tests read and the git version
# match a run that passed; --force runs it anyway.
#
# On macOS every package finds the real git first on PATH.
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
		sed -n '2,12s/^# \{0,1\}//p' "$0"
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

module=github.com/pavp/bushi
split="internal/agents/claude cmd/bushi internal/agents/opencode"
jobs=${BUSHI_TEST_JOBS:-$(getconf _NPROCESSORS_ONLN)}
case "$jobs" in
'' | *[!0-9]* | 0)
	echo "BUSHI_TEST_JOBS must be a positive integer, got '$jobs'" >&2
	exit 2
	;;
esac
# /usr/bin/git is an xcrun shim that finds the developer directory on every call, which doubles its cost.
if [ "$(uname)" = Darwin ] && git=$(xcrun -f git 2>/dev/null); then
	PATH="$(dirname "$git"):$PATH"
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

go list "$@" > "$work/selected"
go vet $(cat "$work/selected")
for dir in $split; do echo "$module/$dir"; done > "$work/split"
grep -vxFf "$work/split" "$work/selected" > "$work/packages" || true

# A stamp names a passing whole run of a split package; git ignores the directory it lives in.
stamps=
if [ -z "$run" ] && common=$(git rev-parse --git-common-dir 2>/dev/null); then
	stamps="$common/bushi/test-stamps"
fi
# stamp_key hashes what decides the result of the package at $1: its binary $2, and the files its tests read.
stamp_key() {
	local files inputs=.
	# The tests of claude read nothing outside their directory.
	[ "$1" != internal/agents/claude ] || inputs=$1
	files=$(find "$inputs" \( -name .git -o -name .bushi \) -prune -o -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum)
	printf '%s\n' "$(shasum "$2" | cut -d' ' -f1)" "$files" "$(git --version)" | shasum | cut -d' ' -f1
}

mkdir "$work/logs"
: > "$work/tests"
: > "$work/passing"
for dir in $split; do
	grep -qxF "$module/$dir" "$work/selected" || continue
	name=$(basename "$dir")
	go test -c -o "$work/$name.test" "$module/$dir"
	(cd "$dir" && "$work/$name.test" -test.list '^Test') | grep '^Test' > "$work/listed"
	# grep exits 1 when no test matches, which is fine; 2 is an invalid expression.
	grep -E -- "${run:-.}" "$work/listed" > "$work/matched" || [ $? -eq 1 ]
	count=$(wc -l < "$work/matched" | tr -d ' ')
	if [ "$count" -eq 0 ]; then
		echo "no test in $module/$dir matches -run $run" >&2
		continue
	fi
	if [ -n "$stamps" ]; then
		# An assignment of its own, so a hashing failure stops the script instead of shortening the key.
		key=$(stamp_key "$dir" "$work/$name.test")
		if [ -z "$force" ] && [ -f "$stamps/$name-$key" ]; then
			echo "ok  $module/$dir  (cached: $count tests passed with this exact test binary; --force runs them)"
			continue
		fi
		echo "$stamps/$name-$key" >> "$work/passing"
	fi
	sed "s|^|$dir $name |" "$work/matched" >> "$work/tests"
	echo "ok  $module/$dir  $count tests" >> "$work/summary"
done

others=
if [ -s "$work/packages" ]; then
	go test ${run:+-run "$run"} $(cat "$work/packages") > "$work/others.log" 2>&1 &
	others=$!
fi

failed=0
if [ -s "$work/tests" ]; then
	mkdir "$work/shared"
	export work BUSHI_TEST_SHARED="$work/shared"
	# A test that ends its process early, with status 0 too, leaves no result line and counts as failed.
	xargs -P "$jobs" -L 1 bash -c '
		cd "$0" && "$work/$1.test" -test.v -test.count=1 -test.timeout=10m -test.run "^$2\$" > "$work/logs/$1.$2" 2>&1 &&
			grep -qE "^--- (PASS|SKIP): $2 " "$work/logs/$1.$2" || echo "$1.$2" >> "$work/failed"' < "$work/tests" || failed=1
fi
if [ -n "$others" ]; then
	wait "$others" || failed=1
	grep -v '^ok ' "$work/others.log" | grep -v 'no test files' || true
fi
if [ -f "$work/failed" ]; then
	failed=1
	# The end of a log is enough when the process died without a failing test (fatal error, os.Exit, signal).
	while read -r test; do
		echo "=== $test"
		if grep -qE -e '--- FAIL|panic:' "$work/logs/$test"; then cat "$work/logs/$test"; else tail -40 "$work/logs/$test"; fi
	done < "$work/failed"
fi
if [ "$failed" -ne 0 ]; then
	echo "FAIL" >&2
	exit 1
fi
if [ -f "$work/summary" ]; then
	cat "$work/summary"
fi
if [ -s "$work/passing" ]; then
	mkdir -p "$stamps"
	find "$stamps" -type f -mtime +30 -delete
	xargs touch < "$work/passing"
fi
