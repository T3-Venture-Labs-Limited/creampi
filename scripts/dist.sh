#!/usr/bin/env bash
# Build the release archives: scripts/dist.sh VERSION [OUTDIR]
#   creampi_VERSION_linux_amd64.tar.gz   creampi_VERSION_linux_arm64.tar.gz
#   creampi_VERSION_darwin_amd64.tar.gz  creampi_VERSION_darwin_arm64.tar.gz
#   checksums.txt
# Each archive holds the creampi binary and the README, changelog, licence and third-party notices.
# Run it through mise so the pinned Go is used: mise exec -- scripts/dist.sh 0.1.0
set -euo pipefail
version="${1:?usage: scripts/dist.sh VERSION [OUTDIR]}"
out="${2:-dist}"
cd "$(dirname "${BASH_SOURCE[0]}")/.."
rm -rf "$out"; mkdir -p "$out"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  stage="$out/stage-$os-$arch"; mkdir -p "$stage"
  echo "building $os/$arch"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$stage/creampi" ./cmd/creampi
  cp README.md CHANGELOG.md LICENSE THIRD_PARTY.md "$stage/"
  tar -C "$stage" -czf "$out/creampi_${version}_${os}_${arch}.tar.gz" .
  rm -rf "$stage"
done
( cd "$out" && { sha256sum creampi_*.tar.gz 2>/dev/null || shasum -a 256 creampi_*.tar.gz; } > checksums.txt )
echo "wrote $out/:"; ls -1 "$out"
