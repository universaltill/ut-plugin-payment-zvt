#!/usr/bin/env bash
# Builds the WASI module the till executes in-process (ADR-0001).
# Only ./wasm is built: sim/ and cmd/ (native dev tools) never reach the artifact.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
GOOS=wasip1 GOARCH=wasm go build -trimpath -o bin/plugin.wasm ./wasm
echo "built bin/plugin.wasm ($(wc -c < bin/plugin.wasm | tr -d ' ') bytes)"
