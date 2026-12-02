#!/bin/bash
# Builds gotong-server for every supported machine into dist/.
# Usage: scripts/build-server.sh   (from the repo root)
set -e
VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
scripts/build-web.sh
mkdir -p dist
for target in linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64; do
  os=${target%/*}; arch=${target#*/}
  out="dist/gotong-server-$os-$arch"; [ "$os" = windows ] && out="$out.exe"
  GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=$VERSION" -o "$out" ./cmd/gotong-server
  echo "built $out"
done
