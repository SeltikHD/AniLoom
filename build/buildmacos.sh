#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -o "build/aniloom-darwin-$arch" ./cmd/aniloom
done

if command -v lipo >/dev/null; then
    lipo -create build/aniloom-darwin-amd64 build/aniloom-darwin-arm64 -output build/aniloom-darwin-universal
fi
