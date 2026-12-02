#!/usr/bin/env bash
# Puts the deterministic discovered listings of listings-seed.sql into a running test stack (the test
# environment never scrapes live boards). Runs psql inside the stack's postgres container over its local
# socket, so no password is read or passed.
#
# Usage: infra/homelab/test/seed-listings.sh [-p|--project NAME] [-d|--database NAME]
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
project=cvenhanced
db=cvenhanced
while [ $# -gt 0 ]; do
    case "$1" in
        -p | --project) project="$2"; shift 2 ;;
        -d | --database) db="$2"; shift 2 ;;
        *) echo "usage: $0 [-p NAME] [-d DB]" >&2; exit 2 ;;
    esac
done

docker compose -f "$here/../compose.yml" -p "$project" exec -T postgres \
    psql -v ON_ERROR_STOP=1 -q -U postgres -d "$db" < "$here/listings-seed.sql"
echo "seed-listings: listings seeded into $project ($db)"
