#!/bin/sh
# Cross-compile release binaries for the hadron CLI / MCP server.
# These build WITHOUT the embedded web UI (no -tags embedspa), so they need
# no web/dist — the UI is served by the Docker deployment.
#
# Run directly with Go installed, or without Go via:
#   docker run --rm -v "$(pwd)":/app -w /app golang:1.23-alpine sh scripts/release.sh
set -eu

OUT=bin/release
PLATFORMS="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"

rm -rf "$OUT"
mkdir -p "$OUT"

for platform in $PLATFORMS; do
    os=${platform%/*}
    arch=${platform#*/}
    echo "building hadron-$os-$arch"
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 \
        go build -ldflags="-s -w" -o "$OUT/hadron-$os-$arch" ./cmd/hadron
done

cd "$OUT"
sha256sum hadron-* > SHA256SUMS
echo
echo "Release artifacts in $OUT:"
ls -lh
echo
echo "Publish with: gh release create vX.Y.Z $OUT/*"
