#!/bin/sh
# Builds what a version offers: one program per supported platform, and
# checksums.txt with the SHA-256 checksum of each.
#
#   sh scripts/release.sh <version> <output-dir>
#
# The version is stamped into the programs as given; --version prints it. The
# output directory must exist and be empty. If anything fails, the exit code
# is not 0 and what the directory holds must not be published.
#
# The same commit, built with the same Go version, gives the same checksums.
# That is why the settings of the machine and the state of the repository are
# kept out of the build below. Nothing is fetched: the program has no
# dependencies, and the installed Go is used or the build fails.

set -eu

# The supported platforms. Windows is not one: the program runs its commands
# with sh and relies on process groups and flock, and does not build there.
platforms='linux/amd64 linux/arm64 darwin/amd64 darwin/arm64'

fail() {
	echo "release.sh: $1" >&2
	exit "${2:-1}"
}

[ $# -eq 2 ] || fail 'usage: sh scripts/release.sh <version> <output-dir>' 64
version=$1

# The version becomes part of a linker flag, where a space or a quote would
# start something else.
case $version in
'' | -* | *[!0-9A-Za-z.+-]*) fail 'the version may hold only letters, digits and . + -' 64 ;;
esac

unset CDPATH
out=$(cd -- "$2" && pwd) || fail 'the output directory does not exist' 64
[ -z "$(ls -A -- "$out")" ] || fail 'the output directory is not empty' 64
cd -- "$(dirname -- "$0")/.."

export CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 GOEXPERIMENT='' GOFIPS140=off
export GOENV=off GOFLAGS='' GOWORK=off GOTOOLCHAIN=local GOPROXY=off

set --
for platform in $platforms; do
	goos=${platform%/*}
	goarch=${platform#*/}
	name=eulerchecker_${goos}_$goarch
	GOOS=$goos GOARCH=$goarch go build -trimpath -buildvcs=false \
		-ldflags "-X github.com/eulerline/eulerchecker/internal/checker.version=$version" \
		-o "$out/$name" .
	set -- "$@" "$name"
done

cd -- "$out"
if command -v sha256sum >/dev/null; then
	sha256sum "$@" >checksums.txt
else
	shasum -a 256 "$@" >checksums.txt # macOS
fi
