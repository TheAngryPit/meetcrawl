#!/usr/bin/env bash
set -euo pipefail

usage="usage: scripts/release.sh <version> <out-dir>"
raw_version="${1:?$usage}"
out="${2:?$usage}"
version="${raw_version#v}"

if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]]; then
  echo "version must look like 1.2.3 or v1.2.3-rc.1, got: $raw_version" >&2
  exit 2
fi

cd "$(dirname "${BASH_SOURCE[0]}")/.."

if [[ -L "$out" ]]; then
  echo "output directory must not be a symlink: $out" >&2
  exit 2
fi
mkdir -p -- "$out"
out="$(cd -- "$out" && pwd -P)"
first_entry="$(find "$out" -mindepth 1 -maxdepth 1 -print -quit)"
if [[ -n "$first_entry" ]]; then
  echo "output directory is not empty: $out" >&2
  exit 2
fi

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

pkg=github.com/TheAngryPit/meetcrawl/internal/meet/buildinfo

for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  goos="${target%/*}"
  goarch="${target#*/}"
  name="meetcrawl_${version}_${goos}_${goarch}"
  mkdir -p "$stage/$name"
  CGO_ENABLED=0 GOWORK=off GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "-s -w -X $pkg.Version=$version" \
    -o "$stage/$name/meetcrawl" ./cmd/meetcrawl
  cp LICENSE README.md "$stage/$name/"
  COPYFILE_DISABLE=1 tar --no-xattrs -C "$stage" -czf "$out/$name.tar.gz" "$name"
done

host="$(go env GOOS)_$(go env GOARCH)"
native="$stage/meetcrawl_${version}_${host}/meetcrawl"
if [ -x "$native" ]; then
  got="$("$native" --version | sed -n 's/^version: //p')"
  if [ "$got" != "$version" ]; then
    echo "binary reports version '$got', expected '$version'" >&2
    exit 1
  fi
fi

(cd "$out" && shasum -a 256 -- *.tar.gz > checksums.txt)
ls -1 "$out"
