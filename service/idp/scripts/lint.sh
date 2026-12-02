#!/usr/bin/env bash
# Runs golangci-lint on service/idp in the pinned container matching CI.
set -euo pipefail

readonly LINT_IMAGE=golangci/golangci-lint:v2.15.0-alpine
idp_dir="$(cd "$(dirname "$0")/.." && pwd)"
export MSYS_NO_PATHCONV=1
hostpath() { if command -v cygpath > /dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

(cd "$idp_dir" && go mod download)
modcache="$(hostpath "$(cd "$idp_dir" && go env GOMODCACHE)")"

docker run --rm -v "$(hostpath "$idp_dir")":/src:ro -v "$modcache":/go/pkg/mod:ro \
  -w /src "$LINT_IMAGE" golangci-lint run ./...
