#!/usr/bin/env bash
# Copies every Go module the backend needs into service/backend/vendor/ (git-ignored) for offline
# builds or inspection. Run it again after go.mod changes.
#
# Usage (Git Bash on Windows, bash elsewhere), from anywhere: service/backend/scripts/vendor.sh
set -euo pipefail

backend="$(cd "$(dirname "$0")/.." && pwd)"
cd "$backend"
go mod vendor
echo "vendored $(grep -c '^# ' vendor/modules.txt) modules into $backend/vendor"
