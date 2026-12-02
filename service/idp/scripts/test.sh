#!/usr/bin/env bash
# Runs the IdP's unit tests (-race) and PostgreSQL integration tests (-tags integration) in Docker.
set -euo pipefail

readonly GO_IMAGE=golang:1.26.5-trixie
readonly PG_IMAGE=postgres:18.7-alpine3.23

what="${1:-all}"
case "$what" in unit | integration | all) ;; *)
  echo "usage: $0 [unit|integration|all]" >&2
  exit 2
  ;;
esac

idp_dir="$(cd "$(dirname "$0")/.." && pwd)"
export MSYS_NO_PATHCONV=1
hostpath() { if command -v cygpath > /dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

(cd "$idp_dir" && go mod download)
modcache="$(hostpath "$(cd "$idp_dir" && go env GOMODCACHE)")"

network="" pg=""
cleanup() {
  if [ -n "$pg" ]; then docker rm -f "$pg" > /dev/null 2>&1 || true; fi
  if [ -n "$network" ]; then docker network rm "$network" > /dev/null 2>&1 || true; fi
}
trap cleanup EXIT

go_test() {
  local args=(--rm -v "$(hostpath "$idp_dir")":/src:ro -v "$modcache":/go/pkg/mod:ro
    -v cvenhanced-idp-go-build-cache:/root/.cache/go-build -w /src
    -e GOFLAGS=-mod=readonly -e GOPROXY=off -e GOTOOLCHAIN=local -e CGO_ENABLED=1)
  if [ -n "$network" ]; then args+=(--network "$network"); fi
  if [ -n "${TEST_DATABASE_URL:-}" ]; then args+=(-e TEST_DATABASE_URL); fi
  docker run "${args[@]}" "$GO_IMAGE" go test -race -count=1 "$@" ./...
}

if [ "$what" != integration ]; then
  echo "== idp unit tests"
  go_test
fi

if [ "$what" != unit ]; then
  if [ -z "${TEST_DATABASE_URL:-}" ]; then
    suffix="$$-$RANDOM"
    network="cvenhanced-idp-test-$suffix"
    docker network create "$network" > /dev/null
    pg="cvenhanced-idp-test-pg-$suffix"
    docker run -d --name "$pg" --network "$network" -e POSTGRES_PASSWORD=throwaway-test-only "$PG_IMAGE" > /dev/null
    for _ in $(seq 1 30); do
      if docker exec "$pg" pg_isready -q -U postgres -h 127.0.0.1; then break; fi
      sleep 1
    done
    export TEST_DATABASE_URL="postgres://postgres:throwaway-test-only@${pg}:5432/postgres?sslmode=disable"
  fi
  echo "== idp integration tests"
  go_test -tags integration
fi
