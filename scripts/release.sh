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
# Built from a clean checkout, the same commit gives the same checksums with
# the same Go version. Nothing here checks that the checkout is clean: a source
# file that is not committed, ignored ones included, is built in without a word.
# What is kept out of the build below is the commit history and the Go settings
# of the machine that are known to change a program. Nothing is fetched: the
# program has no dependencies, and if it needed one that is not there, or a
# newer Go, the build would fail.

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

# For cd these two do not name a directory: '' is the current one and - the
# previous one.
case $2 in
'' | -) fail 'the output directory must be given by its path' 64 ;;
esac

unset CDPATH
out=$(cd -- "$2" && pwd) || fail 'the output directory does not exist' 64
# -q, because $() would drop a name that is only line breaks.
held=$(ls -Aq -- "$out") || fail 'the output directory cannot be read' 64
[ -z "$held" ] || fail 'the output directory is not empty' 64
scripts=$(dirname -- "$0")
cd -- "$scripts/.."

export CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 GOEXPERIMENT='' GOFIPS140=off
export GOENV=off GO111MODULE=on GOFLAGS='' GOWORK=off GOTOOLCHAIN=local GO_EXTLINK_ENABLED=0
# GOPROXY=off alone does not cover the modules that GOPRIVATE names.
export GOPROXY=off GONOPROXY=none
# Another Go's files, and debug settings of the compiler.
unset GOROOT GOCOMPILEDEBUG GOCLOBBERDEADHASH GOSSADIR GOSSAFUNC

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
