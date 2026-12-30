#!/usr/bin/env bash
# Runs the suite like `go test ./...`. The tests of the packages in split run one at a time in their package
# (most call t.Setenv, which rules out t.Parallel), so each runs in a process of its own, as many at once as
# the machine has cores (BUSHI_TEST_JOBS changes that). CI runs this script too.
#
# Usage: scripts/test.sh [--all] [--part I/N] [-run REGEX] [PACKAGE...]
# With no arguments it runs every package. PACKAGE takes go list patterns (./internal/size, ./...).
# -run keeps only the matching tests; in the split packages it matches top-level test names only.
# A test of a split package is skipped when nothing it ran, mentions or read changed since it passed on this
# machine, by the coverage of that run; go test does the same for each other package. A test that uses an
# environment variable is not run again when only the variable changes. --all runs every test, and so does -run
# for the ones it matches.
# --part runs the I-th of N disjoint parts, which together are the whole run; CI runs one part per job.
#
# On macOS every package finds the real git first on PATH.
set -euo pipefail
cd "$(dirname "$0")/.."

run=
all=
part=1
parts=1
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
	--part)
		if ! [[ ${2:-} =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] || [ "${BASH_REMATCH[1]}" -gt "${BASH_REMATCH[2]}" ]; then
			echo "--part needs I/N, such as 1/4, with I from 1 to N" >&2
			exit 2
		fi
		part=${BASH_REMATCH[1]}
		parts=${BASH_REMATCH[2]}
		shift 2
		;;
	--all)
		all=1
		shift
		;;
	-h | --help)
		sed -n '2,15s/^# \{0,1\}//p' "$0"
		exit 0
		;;
	-*)
		echo "unknown option $1; usage: scripts/test.sh [--all] [--part I/N] [-run REGEX] [PACKAGE...]" >&2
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
if [ "$part" -eq 1 ]; then
	go vet $(cat "$work/selected")
fi
for dir in $split; do echo "$module/$dir"; done > "$work/split"
# in_part keeps the lines of this part: every parts-th line, so neighbours of a like cost spread out.
in_part() {
	awk -v part="$part" -v parts="$parts" 'NR % parts == part % parts'
}
grep -vxFf "$work/split" "$work/selected" | in_part > "$work/packages" || true

# What passed is kept where git ignores it, for every worktree of the repository. CI starts without it, and a part
# of a run says too little to be worth keeping.
store=
if [ "$parts" -eq 1 ] && common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null); then
	store="$common/bushi/test-passes.json"
	setup="$(go version) $(git --version) $(node --version 2>/dev/null || true) $(shasum go.mod go.sum)"
	# Passes picked by other rules may miss a dependency these rules see.
	setup="$setup $(find internal/testreach scripts/testpick -name '*.go' ! -name '*_test.go' -print0 | LC_ALL=C sort -z | xargs -0 cat | shasum)"
	go build -o "$work/testpick" ./scripts/testpick
fi
tree() {
	find . \( -name .git -o -name .bushi \) -prune -o -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum | shasum
}
before=$(tree)

mkdir "$work/logs" "$work/gocover"
# A binary built with -cover warns on stderr without it, also when a test starts it again.
export GOCOVERDIR="$work/gocover"
: > "$work/tests"
for dir in $split; do
	grep -qxF "$module/$dir" "$work/selected" || continue
	name=$(basename "$dir")
	go test -c ${store:+-cover -coverpkg=./...} -o "$work/$name.test" "$module/$dir"
	(cd "$dir" && "$work/$name.test" -test.list '^Test') | grep '^Test' > "$work/listed"
	# grep exits 1 when no test matches, which is fine; 2 is an invalid expression.
	grep -E -- "${run:-.}" "$work/listed" > "$work/matched" || [ $? -eq 1 ]
	if [ ! -s "$work/matched" ]; then
		echo "no test in $module/$dir matches -run $run" >&2
		continue
	fi
	in_part < "$work/matched" > "$work/mine"
	if [ -n "$store" ]; then
		(cd "$dir" && "$work/$name.test" -test.run '^$' -test.coverprofile="$work/logs/$name.base" > /dev/null 2>&1)
		sed "s|^|$dir |" "$work/mine" > "$work/candidates"
		pick=changed
		if [ -n "$all$run" ]; then pick=all; fi
		"$work/testpick" "$pick" "$store" "$setup" < "$work/candidates" | cut -d' ' -f2 > "$work/picked"
	else
		cp "$work/mine" "$work/picked"
	fi
	count=$(wc -l < "$work/picked" | tr -d ' ')
	unchanged=$(($(wc -l < "$work/mine") - count))
	sed "s|^|$dir $name |" "$work/picked" >> "$work/tests"
	echo "ok  $module/$dir  $count tests$([ "$unchanged" -eq 0 ] || echo ", $unchanged unchanged since they passed (--all runs them)")" >> "$work/summary"
done

others=
if [ -s "$work/packages" ]; then
	go test ${all:+-count=1} ${run:+-run "$run"} $(cat "$work/packages") > "$work/others.log" 2>&1 &
	others=$!
fi

failed=0
if [ -s "$work/tests" ]; then
	mkdir "$work/shared"
	export work store BUSHI_TEST_SHARED="$work/shared"
	# A test that ends its process early, with status 0 too, leaves no result line and counts as failed.
	xargs -P "$jobs" -L 1 bash -c '
		cd "$0" && "$work/$1.test" -test.v -test.count=1 -test.timeout=10m -test.run "^$2\$" \
			${store:+-test.coverprofile="$work/logs/$1.$2.cover" -test.testlogfile="$work/logs/$1.$2.opened"} > "$work/logs/$1.$2.log" 2>&1 &&
			grep -qE "^--- (PASS|SKIP): $2 " "$work/logs/$1.$2.log" || echo "$1.$2" >> "$work/failed"' < "$work/tests" || failed=1
fi
if [ -n "$others" ]; then
	wait "$others" || failed=1
	grep -v '^ok ' "$work/others.log" | grep -v 'no test files' || true
fi
if [ -n "$store" ] && [ -s "$work/tests" ]; then
	if [ "$before" = "$(tree)" ]; then
		cut -d' ' -f1,3 "$work/tests" | "$work/testpick" record "$store" "$setup" "$work/logs"
	else
		echo "files changed during the run, so its passes are not remembered" >&2
	fi
fi
if [ -f "$work/failed" ]; then
	failed=1
	# The end of a log is enough when the process died without a failing test (fatal error, os.Exit, signal).
	while read -r test; do
		echo "=== $test"
		if grep -qE -e '--- FAIL|panic:' "$work/logs/$test.log"; then cat "$work/logs/$test.log"; else tail -40 "$work/logs/$test.log"; fi
	done < "$work/failed"
fi
if [ "$failed" -ne 0 ]; then
	echo "FAIL" >&2
	exit 1
fi
if [ -f "$work/summary" ]; then
	cat "$work/summary"
fi