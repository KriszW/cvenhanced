#!/usr/bin/env bash
# Runs the cvenhanced local stack (infra/homelab/compose.yml): the Git Bash and Linux twin of
# scripts/stack.ps1, with the same commands and defaults.
#
# Usage, from anywhere:
#   scripts/stack.sh <command> [--project cvenhanced] [--port 8480] [--secrets-dir <folder>]
#                    [--compose-override <file>] [--ai-fixtures <folder>] [--service <name>]
#                    [--follow] [--yes]
#
#   up       creates missing database secrets (scripts/init-local-secrets.sh), vendors the backend's
#            Go modules (service/backend/scripts/vendor.sh), builds the images, starts the stack,
#            waits until every service is healthy, runs the smoke test and prints the URL
#   down     stops and removes the containers and networks; the database volume stays
#   restart  restarts the running containers (--service backend for one), e.g. after adding an AI key
#   logs     the last 200 log lines (--service <name> for one, --follow to keep following)
#   ps       the containers and their health
#   smoke    the smoke test against the running stack (infra/homelab/tests/smoke.sh)
#   reset    down and delete the data volumes, database and uploaded files (needs --yes): the data is gone
#
# A developer session runs its own stack next to the user's: --project cve-<slice> --port 848x.
# --ai-fixtures <folder> runs the backend's AI gateway on the fake provider, answering from the files
# in that folder (fictional data only), mounted read-only (infra/homelab/compose.ai-fixtures.yml);
# pass it to every command of that stack.
set -euo pipefail

usage() {
    sed -n '5,8p' "$0" >&2
    exit 2
}

command="${1:-up}"
[ $# -gt 0 ] && shift
case "$command" in up | down | restart | logs | ps | smoke | reset) ;; -h | --help) usage ;; *)
    echo "unknown command: $command" >&2
    usage
    ;;
esac

project=cvenhanced
port=8480
secrets_dir="$HOME/.cvenhanced-secrets/local"
override=""
fixtures=""
service=""
follow=0
yes=0
while [ $# -gt 0 ]; do
    case "$1" in
    --project) project="$2"; shift 2 ;;
    --port) port="$2"; shift 2 ;;
    --secrets-dir) secrets_dir="$2"; shift 2 ;;
    --compose-override) override="$2"; shift 2 ;;
    --ai-fixtures) fixtures="$2"; shift 2 ;;
    --service) service="$2"; shift 2 ;;
    --follow) follow=1; shift ;;
    --yes) yes=1; shift ;;
    *) echo "unknown option: $1" >&2; usage ;;
    esac
done
[[ $project =~ ^[a-z0-9][a-z0-9_-]*$ ]] || { echo "--project: lower-case letters, digits, - and _ only" >&2; exit 2; }
[[ $port =~ ^[0-9]+$ ]] && [ "$port" -ge 1024 ] && [ "$port" -le 65535 ] || { echo "--port: 1024-65535" >&2; exit 2; }

# Relative paths are taken from where the script was started.
abspath() { case "$1" in /* | [A-Za-z]:*) printf '%s' "$1" ;; *) printf '%s/%s' "$PWD" "$1" ;; esac; }
secrets_dir="$(abspath "$secrets_dir")"
[ -z "$override" ] || override="$(abspath "$override")"
[ -z "$fixtures" ] || fixtures="$(abspath "$fixtures")"

repo="$(cd "$(dirname "$0")/.." && pwd)"
cd "$repo"
# Git Bash: keep container paths as they are, and hand Docker Windows paths (C:/...).
export MSYS_NO_PATHCONV=1
hostpath() { if command -v cygpath > /dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

step() { printf '\n== %s\n' "$1"; }

compose() {
    local files=(--file "$(hostpath "$repo/infra/homelab/compose.yml")")
    if [ -n "$fixtures" ]; then files+=(--file "$(hostpath "$repo/infra/homelab/compose.ai-fixtures.yml")"); fi
    if [ -n "$override" ]; then files+=(--file "$(hostpath "$override")"); fi
    docker compose --project-name "$project" "${files[@]}" "$@"
}

assert_docker() {
    docker info --format '{{.ServerVersion}}' > /dev/null 2>&1 || {
        echo 'Docker is not reachable: start Docker (Docker Desktop: wait for "Engine running") and try again.' >&2
        exit 1
    }
}

port_in_use() {
    if command -v ss > /dev/null 2>&1; then
        ss -Htln "sport = :$port" | grep -q .
    elif command -v netstat > /dev/null 2>&1; then
        netstat -an 2> /dev/null | grep -Eiq "[:.]${port}[[:space:]].*(LISTEN|ABH)"
    else
        return 1
    fi
}

own_proxy() {
    docker ps -q --filter "label=com.docker.compose.project=$project" --filter 'label=com.docker.compose.service=proxy'
}

# Without the default provenance attestation an unchanged image keeps its id, so a second `up` leaves
# running containers alone instead of recreating them.
export CVE_PROJECT="$project" CVE_PORT="$port" BUILDX_NO_DEFAULT_ATTESTATIONS=1
CVE_SECRETS_DIR="$(hostpath "$secrets_dir")"
export CVE_SECRETS_DIR
if [ -n "$fixtures" ]; then
    [ -d "$fixtures" ] || { echo "--ai-fixtures: no such folder: $fixtures" >&2; exit 2; }
    CVE_AI_FIXTURES_DIR="$(hostpath "$fixtures")"
    # The smoke test then checks that the backend runs on the fake provider.
    export CVE_AI_FIXTURES_DIR CVE_AI_PROVIDER=fake
fi
# Linux: the backend runs as the owner of the secrets folder (mode 700), so that it can open the files.
if [ "$(uname -s)" = Linux ]; then
    CVE_BACKEND_USER="$(id -u):$(id -g)"
    export CVE_BACKEND_USER
fi

case "$command" in
up)
    assert_docker
    if port_in_use && [ -z "$(own_proxy)" ]; then
        echo "Port $port is in use by another program. Stop it, or choose another port: scripts/stack.sh up --port <port>" >&2
        exit 1
    fi
    step "Secrets"
    scripts/init-local-secrets.sh "$secrets_dir"
    CVE_COMMIT="$(git rev-parse --short HEAD 2> /dev/null || echo unknown)"
    CVE_VERSION="$(git describe --tags --always --dirty 2> /dev/null || echo dev)"
    export CVE_COMMIT CVE_VERSION
    step "Build (project $project)"
    compose build
    step "Start and wait until healthy"
    compose up --detach --wait --wait-timeout 300 --remove-orphans
    step "Smoke test"
    infra/homelab/tests/smoke.sh
    printf '\nCVEnhanced is running at http://localhost:%s  (project %s)\n' "$port" "$project"
    ;;
down)
    assert_docker
    compose down --remove-orphans
    ;;
restart)
    assert_docker
    if [ -n "$service" ]; then compose restart "$service"; else compose restart; fi
    compose up --detach --wait --wait-timeout 300 --no-build --no-recreate
    ;;
logs)
    assert_docker
    args=(logs --tail 200)
    [ "$follow" = 1 ] && args+=(--follow)
    [ -n "$service" ] && args+=("$service")
    compose "${args[@]}"
    ;;
ps)
    assert_docker
    compose ps --all
    ;;
smoke)
    assert_docker
    infra/homelab/tests/smoke.sh
    ;;
reset)
    if [ "$yes" != 1 ]; then
        echo "reset deletes the database and the uploaded files of project $project. Run it again with --yes to confirm." >&2
        exit 1
    fi
    assert_docker
    compose down --volumes --remove-orphans
    ;;
esac
