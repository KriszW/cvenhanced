#!/usr/bin/env bash
# Lints the API contract (service/api/openapi.yaml) with the Redocly CLI's strict rules
# (service/api/redocly.yaml) in its pinned container.
#
# Usage (Git Bash on Windows, bash elsewhere), from anywhere: service/backend/scripts/lint-spec.sh
set -euo pipefail

readonly REDOCLY_IMAGE=redocly/cli:2.84.0

api="$(cd "$(dirname "$0")/../../api" && pwd)"
export MSYS_NO_PATHCONV=1
hostpath() { if command -v cygpath > /dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

docker run --rm -v "$(hostpath "$api")":/spec:ro -w /spec \
  -e REDOCLY_TELEMETRY=off -e REDOCLY_SUPPRESS_UPDATE_NOTICE=true \
  "$REDOCLY_IMAGE" lint openapi.yaml
