#!/usr/bin/env bash
# Live feasibility check of the browser fetcher against the real job boards (A-10, D-25). Opt-in,
# never part of scripts/test-all.sh. Builds the sidecar, runs it on 127.0.0.1 only for the length of
# the check, renders each page once (slowly, without signing in) through the Go client, and keeps
# the HTML in test-results/browser-live/ (gitignored) for adapter work.
#
#   service/browser/scripts/live-check.sh [--port PORT]    (default 8589)
set -euo pipefail
repo="$(cd "$(dirname "$0")/../../.." && pwd)"
port=8589
while [ $# -gt 0 ]; do
    case "$1" in
        --port) port="$2"; shift 2 ;;
        *) echo "usage: $0 [--port PORT]" >&2; exit 2 ;;
    esac
done
name="cve-browser-live-$port"
export MSYS_NO_PATHCONV=1
native_path() { if command -v cygpath > /dev/null 2>&1; then cygpath -w "$1"; else printf '%s' "$1"; fi; }

docker build -q --target runtime -t "$name" "$(native_path "$repo/service/browser")" > /dev/null
cleanup() { docker rm -f "$name" > /dev/null 2>&1 || true; docker rmi "$name" > /dev/null 2>&1 || true; }
trap cleanup EXIT
docker run -d --rm --name "$name" --init --shm-size=512m --read-only --tmpfs /tmp \
    --cap-drop ALL --security-opt no-new-privileges:true \
    -p "127.0.0.1:$port:3000" "$name" > /dev/null
for _ in $(seq 1 30); do
    curl -fsS "http://127.0.0.1:$port/healthz" > /dev/null 2>&1 && break
    sleep 1
done

out="$repo/test-results/browser-live"
mkdir -p "$out"
out="$(native_path "$out")"
(cd "$repo/service/backend" && CVE_BROWSER_URL="http://127.0.0.1:$port" CVE_LIVE_OUT="$out" \
    go test -tags live -count=1 -run TestLive -v -timeout 20m ./internal/platform/browserfetch/)
echo "sidecar log (hosts, statuses, durations):"
docker logs "$name" 2>&1 | tail -n 20
