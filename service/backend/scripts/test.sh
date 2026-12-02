#!/usr/bin/env bash
# Runs the backend's Go tests as CI does (.github/workflows/ci.yml): in the pinned Go image
# (Debian trixie: it has the C toolchain the race detector needs) with -race, unit tests, then
# integration tests (-tags integration) against a throwaway PostgreSQL and Gotenberg. The host's Go
# module cache is mounted read-only.
#
# Usage (Git Bash on Windows, bash elsewhere), from anywhere:
#   service/backend/scripts/test.sh [unit|integration|all]      (default: all)
#
# TEST_DATABASE_URL: a PostgreSQL reachable from inside the test container, as a user that may
# create databases (e.g. postgres://postgres:<pw>@host.docker.internal:55481/postgres?sslmode=disable).
# Unset: the script starts postgres:18.7-alpine3.23 on its own Docker network with a throwaway
# password and removes both afterwards.
#
# TEST_GOTENBERG_URL: a Gotenberg reachable from inside the test container, for the PDF tests of
# internal/platform/cvdoc. Unset: the script starts gotenberg/gotenberg:8.40.0-chromium (the local
# stack's image and flags: JavaScript off, Chromium limited to the request's files) on the same network.
set -euo pipefail

readonly GO_IMAGE=golang:1.26.5-trixie
readonly TEST_IMAGE=cvenhanced-go-test:1.26.5-trixie-poppler
readonly PG_IMAGE=postgres:18.7-alpine3.23
readonly GOTENBERG_IMAGE=gotenberg/gotenberg:8.40.0-chromium

what="${1:-all}"
case "$what" in unit | integration | all) ;; *)
  echo "usage: $0 [unit|integration|all]" >&2
  exit 2
  ;;
esac

backend="$(cd "$(dirname "$0")/.." && pwd)"
repo="$(cd "$backend/../.." && pwd)"
# Git Bash: keep container paths as they are, and hand Docker Windows paths.
export MSYS_NO_PATHCONV=1
hostpath() { if command -v cygpath > /dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

# Fill the host's module cache.
(cd "$backend" && go mod download)
modcache="$(hostpath "$(cd "$backend" && go env GOMODCACHE)")"

network="" pg="" gotenberg=""
cleanup() {
  if [ -n "$pg" ]; then docker rm -f "$pg" > /dev/null 2>&1 || true; fi
  if [ -n "$gotenberg" ]; then docker rm -f "$gotenberg" > /dev/null 2>&1 || true; fi
  if [ -n "$network" ]; then docker network rm "$network" > /dev/null 2>&1 || true; fi
}
trap cleanup EXIT

# Ensure the local test container carries poppler-utils (pdftotext), matching CI and the backend image.
if [ -z "$(docker images -q "$TEST_IMAGE")" ]; then
  docker build -q -t "$TEST_IMAGE" - <<EOF > /dev/null
FROM ${GO_IMAGE}
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends poppler-utils && rm -rf /var/lib/apt/lists/*
EOF
fi

go_test() {
  local args=(--rm -v "$(hostpath "$repo")":/src:ro -v "$modcache":/go/pkg/mod:ro
    -v cvenhanced-go-build-cache:/root/.cache/go-build -w /src/service/backend
    -e GOFLAGS=-mod=readonly -e GOPROXY=off -e GOTOOLCHAIN=local -e CGO_ENABLED=1)
  if [ -n "$network" ]; then args+=(--network "$network"); fi
  if [ -n "${TEST_DATABASE_URL:-}" ]; then args+=(-e TEST_DATABASE_URL); fi
  if [ -n "${TEST_GOTENBERG_URL:-}" ]; then args+=(-e TEST_GOTENBERG_URL); fi
  docker run "${args[@]}" "$TEST_IMAGE" go test -race -count=1 "$@" ./...
}

if [ "$what" != integration ]; then
  echo "== unit tests"
  go_test
fi

if [ "$what" != unit ]; then
  suffix="$$-$RANDOM"
  if [ -z "${TEST_DATABASE_URL:-}" ] || [ -z "${TEST_GOTENBERG_URL:-}" ]; then
    network="cvenhanced-test-$suffix"
    docker network create "$network" > /dev/null
  fi
  if [ -z "${TEST_GOTENBERG_URL:-}" ]; then
    gotenberg="cvenhanced-test-gotenberg-$suffix"
    docker run -d --name "$gotenberg" --network "$network" "$GOTENBERG_IMAGE" gotenberg --gotenberg-hide-banner \
      --api-timeout=60s --api-disable-download-from --webhook-disable --pdfengines-disable-routes \
      --chromium-disable-javascript '--chromium-allow-list=^file:///tmp/.*' --chromium-deny-private-ips > /dev/null
    export TEST_GOTENBERG_URL="http://$gotenberg:3000"
  fi
  if [ -z "${TEST_DATABASE_URL:-}" ]; then
    pg="cvenhanced-test-pg-$suffix"
    docker run -d --name "$pg" --network "$network" -e POSTGRES_PASSWORD=throwaway-test-only "$PG_IMAGE" > /dev/null
    # TCP readiness: the image's first-start server listens on the socket only.
    for _ in $(seq 1 60); do
      if docker exec "$pg" pg_isready -q -U postgres -h 127.0.0.1; then break; fi
      sleep 1
    done
    export TEST_DATABASE_URL="postgres://postgres:throwaway-test-only@$pg:5432/postgres?sslmode=disable"
  fi
  if [ -n "$gotenberg" ]; then
    for _ in $(seq 1 60); do
      if docker exec "$gotenberg" curl -fsS -o /dev/null http://127.0.0.1:3000/health; then break; fi
      sleep 1
    done
  fi
  echo "== integration tests"
  go_test -tags integration
fi
