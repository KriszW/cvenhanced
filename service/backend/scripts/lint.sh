#!/usr/bin/env bash
# Runs golangci-lint (configuration: service/backend/.golangci.yml) in its pinned container, on the
# host's Go module cache mounted read-only. Zero findings is the bar.
#
# Usage (Git Bash on Windows, bash elsewhere), from anywhere: service/backend/scripts/lint.sh
set -euo pipefail

readonly LINT_IMAGE=golangci/golangci-lint:v2.15.0-alpine

backend="$(cd "$(dirname "$0")/.." && pwd)"
repo="$(cd "$backend/../.." && pwd)"
export MSYS_NO_PATHCONV=1
hostpath() { if command -v cygpath > /dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

(cd "$backend" && go mod download)
modcache="$(hostpath "$(cd "$backend" && go env GOMODCACHE)")"

docker run --rm -v "$(hostpath "$repo")":/src:ro -v "$modcache":/go/pkg/mod:ro \
  -v cvenhanced-golangci-cache:/root/.cache -w /src/service/backend \
  -e GOFLAGS=-mod=readonly -e GOPROXY=off -e GOTOOLCHAIN=local \
  "$LINT_IMAGE" golangci-lint run ./...
