#!/bin/sh
# Build the release archives and their checksums.
#
#   scripts/build-release.sh OUTDIR
#
# Keep OUTDIR outside the repo: untracked files would mark the binaries as
# built from a modified checkout.
set -eu

out=${1:?usage: $0 OUTDIR}
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$(dirname "$0")/.."

version=$(sed -nE 's/^const Version = "([0-9]+\.[0-9]+\.[0-9]+)"$/\1/p' internal/bot/bot.go)
[ -n "$version" ] || { echo "no version found in internal/bot/bot.go" >&2; exit 1; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
	os=${target%/*}
	arch=${target#*/}
	name="shinkansen_${version}_${os}_${arch}"
	bin=shinkansen
	[ "$os" != windows ] || bin=shinkansen.exe

	mkdir "$work/$name"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch \
		go build -trimpath -ldflags="-s -w" -o "$work/$name/$bin" ./cmd/shinkansen
	cp -R README.md deploy "$work/$name/"

	if [ "$os" = windows ]; then
		rm -f "$out/$name.zip"
		(cd "$work" && zip -qr "$out/$name.zip" "$name")
	else
		tar -C "$work" -czf "$out/$name.tar.gz" "$name"
	fi
	echo "built $name"
done

cd "$out"
if command -v sha256sum >/dev/null; then
	sha256sum "shinkansen_${version}_"* >checksums.txt
else
	shasum -a 256 "shinkansen_${version}_"* >checksums.txt
fi
