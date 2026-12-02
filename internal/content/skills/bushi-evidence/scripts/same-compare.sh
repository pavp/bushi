#!/bin/sh
# Compare two capture folders of a same criterion. Exit 0 identical, 1 differs, 2 not a valid comparison.
set -u
usage() { echo "usage: sh same-compare.sh <base> <branch> [--masks <file>] [--present <file>]" >&2; exit 2; }
[ $# -ge 2 ] || usage
base=$1 branch=$2
shift 2
masks= present=
while [ $# -gt 0 ]; do
	case $1 in
	--masks) [ $# -ge 2 ] || usage; masks=$2; shift 2 ;;
	--present) [ $# -ge 2 ] || usage; present=$2; shift 2 ;;
	*) usage ;;
	esac
done
[ -d "$base" ] && [ -d "$branch" ] || { echo "not valid: a side is not a folder" >&2; exit 2; }
work=$(mktemp -d) || exit 2
trap 'rm -rf "$work"' EXIT
(cd "$base" && find . -type f | sort) > "$work/base.list"
(cd "$branch" && find . -type f | sort) > "$work/branch.list"
n=$(wc -l < "$work/base.list" | tr -d ' ')
[ "$n" -gt 0 ] || { echo "not valid: the base side is empty" >&2; exit 2; }
if ! cmp -s "$work/base.list" "$work/branch.list"; then
	echo "not valid: the two sides hold different files:" >&2
	diff "$work/base.list" "$work/branch.list" | grep '^[<>]' >&2
	exit 2
fi
normalize() {
	if [ -n "$masks" ]; then sed -E -f "$masks" "$1"; else cat "$1"; fi
}
if [ -n "$present" ]; then
	[ -f "$present" ] && [ -r "$present" ] || { echo "not valid: cannot read the markers file $present" >&2; exit 2; }
	while IFS='	' read -r path text; do
		[ -n "$path" ] || continue
		[ -n "$text" ] || { echo "not valid: empty marker for $path" >&2; exit 2; }
		for side in "$base" "$branch"; do
			grep -qF -- "$text" "$side/$path" 2>/dev/null || { echo "not valid: marker \"$text\" missing from $side/$path" >&2; exit 2; }
		done
	done < "$present"
fi
same=0 differ=0 skipped=0
while read -r f; do
	case $f in
	*.png | *.jpg | *.jpeg | *.webm | *.mp4)
		echo "not compared: ${f#./}"
		skipped=$((skipped + 1))
		continue
		;;
	esac
	normalize "$base/$f" > "$work/a" 2>/dev/null || { echo "not valid: cannot read $base/$f" >&2; exit 2; }
	normalize "$branch/$f" > "$work/b" 2>/dev/null || { echo "not valid: cannot read $branch/$f" >&2; exit 2; }
	if cmp -s "$work/a" "$work/b"; then
		same=$((same + 1))
	else
		echo "differs: ${f#./}"
		diff "$work/a" "$work/b" | head -20 | sed 's/^/  /'
		differ=$((differ + 1))
	fi
done < "$work/base.list"
echo "compared $n files: $same identical, $differ differ, $skipped not compared"
[ "$differ" -eq 0 ] || exit 1
exit 0
