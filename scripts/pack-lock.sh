#!/usr/bin/env bash
# Resolves internal/pack/files/pack.json into pack-lock.json: every package with its exact version, address and checksum, for
# every platform. Nothing is installed and no package's scripts run. Then try the set: CREAMPI_TEST_DOWNLOAD=/tmp/x
# go test ./internal/pack -run RealInstall
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../internal/pack/files"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
cp pack.json "$tmp/package.json"
(cd "$tmp" && npm install --package-lock-only --legacy-peer-deps --ignore-scripts --no-audit --no-fund >/dev/null)
cp "$tmp/package-lock.json" pack-lock.json
echo "wrote internal/pack/files/pack-lock.json"
