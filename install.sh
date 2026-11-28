#!/bin/sh
# Installs bushi from a GitHub release. Fetch this script from a tag, not main:
#   curl -fsSL https://raw.githubusercontent.com/pavp/bushi/<tag>/install.sh | sh
# Pass a version (sh install.sh 1.2.0) to install that release; this is also how to go back to one.
set -eu

base="${BUSHI_RELEASE_BASE:-https://github.com/pavp/bushi}"
dir="${BUSHI_INSTALL_DIR:-$HOME/.local/bin}"
version="${1:-${BUSHI_VERSION:-}}"

fail() {
	echo "install.sh: $*" >&2
	exit 1
}

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "unsupported system $(uname -s); bushi supports macOS and Linux" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "unsupported architecture $(uname -m)" ;;
esac

if [ -z "$version" ]; then
	location=$(curl -fsSI "$base/releases/latest" | sed -n 's/^[Ll]ocation: *//p' | tr -d '\r')
	tag="${location##*/}"
	case "$tag" in
	v[0-9]*) ;;
	*) fail "could not find the latest release at $base/releases/latest" ;;
	esac
	version="${tag#v}"
fi
version="${version#v}"
case "$version" in
*[!0-9.]* | "") fail "version $version is not X.Y.Z" ;;
esac
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || fail "version $version is not X.Y.Z"

name="bushi_${version}_${os}_${arch}.tar.gz"
url="$base/releases/download/v$version"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL -o "$tmp/$name" "$url/$name" || fail "could not download $url/$name"
curl -fsSL -o "$tmp/checksums.txt" "$url/checksums.txt" || fail "could not download $url/checksums.txt"
want=$(awk -v n="$name" '$2 == n || $2 == "*" n { print $1 }' "$tmp/checksums.txt")
[ -n "$want" ] || fail "checksums.txt has no entry for $name; nothing was installed"
if command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$tmp/$name" | awk '{ print $1 }')
else
	got=$(shasum -a 256 "$tmp/$name" | awk '{ print $1 }')
fi
[ "$got" = "$want" ] || fail "checksum mismatch for $name; nothing was installed"

tar -xzf "$tmp/$name" -C "$tmp" bushi
mkdir -p "$dir"
# A new file renamed over the old one: macOS kills an arm64 binary that is modified in place.
cp "$tmp/bushi" "$dir/.bushi.install"
chmod 755 "$dir/.bushi.install"
mv -f "$dir/.bushi.install" "$dir/bushi"

echo "Installed bushi $version to $dir/bushi"
case ":$PATH:" in
*":$dir:"*) ;;
*) echo "Add $dir to PATH, then run: bushi install" && exit 0 ;;
esac
echo "Next: bushi install"
