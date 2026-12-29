#!/bin/sh
# Builds the downloadable files into dist/release. It publishes nothing.
set -eu
cd "$(dirname "$0")/.."
version=${1:?usage: scripts/release.sh 0.4.0}
out=dist/release
rm -rf "$out"
mkdir -p "$out"
go vet ./...
go test ./...
[ -f LICENSE ] || echo "warning: there is no LICENSE file, so do not publish these builds" >&2
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os=${target%/*}
  arch=${target#*/}
  work=$(mktemp -d)
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags="-s -w -X github.com/farjadtahir/uploy/internal/cli.Version=$version" \
    -o "$work/uploy$([ "$os" != windows ] || echo .exe)" ./cmd/uploy
  cp README.md SECURITY.md "$work/"
  [ ! -f LICENSE ] || cp LICENSE "$work/"
  COPYFILE_DISABLE=1 tar --no-xattrs -czf "$out/uploy_${version}_${os}_${arch}.tar.gz" -C "$work" .
  rm -rf "$work"
done
go list -m all > "$out/dependencies.txt"
cd "$out"
if command -v sha256sum >/dev/null; then sha256sum ./*.tar.gz; else shasum -a 256 ./*.tar.gz; fi | sed 's| \./| |' > SHA256SUMS
cat SHA256SUMS
