#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

CGO_ENABLED=1 GOOS=linux go build -trimpath -o build/aniloom-linux ./cmd/aniloom
