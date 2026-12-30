#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

CGO_ENABLED=0 GOOS=windows GOARCH="${GOARCH:-amd64}" go build -trimpath -o build/aniloom.exe ./cmd/aniloom
