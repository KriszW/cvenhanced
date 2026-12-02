#!/usr/bin/env bash
# Builds the backend Docker image directly from source (no private tokens or host vendor step
# required). Version and commit come from git unless VERSION / COMMIT are set.
#
# Usage (Git Bash on Windows, bash elsewhere), from anywhere:
#   service/backend/scripts/build-image.sh [tag]        (default: cvenhanced-backend:dev)
set -euo pipefail

tag="${1:-cvenhanced-backend:dev}"
backend="$(cd "$(dirname "$0")/.." && pwd)"
export MSYS_NO_PATHCONV=1
hostpath() { if command -v cygpath > /dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

commit="${COMMIT:-$(git -C "$(hostpath "$backend")" rev-parse --short HEAD 2> /dev/null || echo unknown)}"
version="${VERSION:-$(git -C "$(hostpath "$backend")" describe --tags --always --dirty 2> /dev/null || echo dev)}"

docker build --build-arg VERSION="$version" --build-arg COMMIT="$commit" \
  -t "$tag" "$(hostpath "$backend")"
echo "built $tag (version $version, commit $commit)"
