#!/bin/bash
# Builds the files for a GitHub release of Gotong Server into dist/release-<tag>:
# gotong-server for macOS and Linux (Intel and ARM), THIRD_PARTY_LICENSES.txt,
# SHA256SUMS and install.sh.
# Usage: scripts/release.sh v0.7.0      (from the repo root, on a Mac or Linux)
# Then upload: gh release create v0.7.0 dist/release-v0.7.0/* --title ... --notes ...
set -euo pipefail
TAG=${1:?usage: scripts/release.sh <tag, e.g. v0.7.0>}
OUT="dist/release-$TAG"
rm -rf "$OUT"; mkdir -p "$OUT"
bash scripts/build-web.sh >/dev/null
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64; do
  os=${target%/*}; arch=${target#*/}
  GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=$TAG" \
    -o "$OUT/gotong-server-$os-$arch" ./cmd/gotong-server
  echo "built gotong-server-$os-$arch"
done
cp install.sh "$OUT/install.sh"
# The licenses of the libraries inside gotong-server; MIT, BSD, ISC and Apache-2.0
# ask for them to go with every copy.
bash scripts/third-party-licenses.sh > "$OUT/THIRD_PARTY_LICENSES.txt"
(cd "$OUT" && if command -v sha256sum >/dev/null; then sha256sum gotong-server-* install.sh THIRD_PARTY_LICENSES.txt; else shasum -a 256 gotong-server-* install.sh THIRD_PARTY_LICENSES.txt; fi) > "$OUT/SHA256SUMS"
cat "$OUT/SHA256SUMS"
echo "release files in $OUT"
