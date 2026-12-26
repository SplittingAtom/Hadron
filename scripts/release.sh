#!/bin/sh
# Cross-compile release binaries for the hadron CLI / MCP server.
# These build WITHOUT the embedded web UI (no -tags embedspa), so they need
# no web/dist — the UI is served by the Docker deployment.
#
# Run directly with Go installed, or without Go via:
#   docker run --rm -v "$(pwd)":/app -w /app golang:1.27-alpine sh scripts/release.sh
set -eu

OUT=bin/release
VERSION=${VERSION:-dev}
COMMIT=${COMMIT:-$(git rev-parse HEAD 2>/dev/null || echo unknown)}
PKG=github.com/splittingatom/hadron/internal/version
PLATFORMS="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"

rm -rf "$OUT"
mkdir -p "$OUT"

for platform in $PLATFORMS; do
    os=${platform%/*}
    arch=${platform#*/}
    echo "building hadron-$os-$arch"
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 \
        go build -ldflags="-s -w -X $PKG.Version=$VERSION -X $PKG.Commit=$COMMIT" -o "$OUT/hadron-$os-$arch" ./cmd/hadron
done

cd "$OUT"
sha256sum hadron-* > SHA256SUMS
echo
echo "Release artifacts in $OUT:"
ls -lh
echo
echo "Publish with: gh release create vX.Y.Z $OUT/*"
