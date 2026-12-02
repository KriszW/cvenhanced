#!/usr/bin/env bash
# Creates the local stack's database and OIDC secrets if they are missing (D-25): one file per
# key in the secrets folder (default ~/.cvenhanced-secrets/local, or the first argument):
#   POSTGRES_PASSWORD    the PostgreSQL superuser (used by postgres and db-bootstrap)
#   DB_OWNER_PASSWORD    the login role cvenhanced, which owns the database (backend and idp)
#   OIDC_CLIENT_SECRET   confidential client secret shared between backend and idp
#   SESSION_SIGNING_KEY  2048-bit RSA private key (PEM) for backend OIDC session tokens
# A missing file gets a newly generated random value; an existing file is never changed. Values are
# never printed: only the key names it created or kept. It never creates the AI keys
# (OPENAI_API_KEY, ANTHROPIC_API_KEY, GEMINI_API_KEY): the user adds those files.
#
# Modes on Linux: folder 700, files 644 (the containers' users read the files through their own
# mounts). Run by scripts/stack.sh up; safe to run any number of times.
#
# Usage (Git Bash on Windows, bash on Linux), from anywhere: scripts/init-local-secrets.sh [folder]
set -euo pipefail

dir="${1:-$HOME/.cvenhanced-secrets/local}"
random_keys=(POSTGRES_PASSWORD DB_OWNER_PASSWORD OIDC_CLIENT_SECRET)

random_value() {
    local value=""
    while [ "${#value}" -lt 32 ]; do
        value+=$(head -c 256 /dev/urandom | LC_ALL=C tr -dc 'A-Za-z0-9')
    done
    printf '%s' "${value:0:32}"
}

generate_rsa_pem() {
    if command -v openssl > /dev/null 2>&1; then
        openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 2> /dev/null && return 0
        openssl genrsa 2048 2> /dev/null && return 0
    fi
    if command -v docker > /dev/null 2>&1; then
        docker run --rm golang:1.26.5-alpine3.23 sh -c \
            'apk add --no-cache openssl >/dev/null && openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 2>/dev/null' && return 0
    fi
    echo "secrets: openssl is required to generate SESSION_SIGNING_KEY" >&2
    return 1
}

if [ ! -d "$dir" ]; then
    (umask 077 && mkdir -p "$dir")
    echo "secrets: created the secrets folder"
fi
chmod 700 "$dir"

for key in "${random_keys[@]}"; do
    file="$dir/$key"
    if [ -e "$file" ]; then
        echo "secrets: kept $key"
        continue
    fi
    # noclobber: never overwrite a file that appeared meanwhile.
    (set -o noclobber && umask 022 && random_value > "$file")
    chmod 644 "$file"
    echo "secrets: created $key"
done

key_file="$dir/SESSION_SIGNING_KEY"
if [ -e "$key_file" ]; then
    echo "secrets: kept SESSION_SIGNING_KEY"
else
    (set -o noclobber && umask 022 && generate_rsa_pem > "$key_file")
    chmod 644 "$key_file"
    echo "secrets: created SESSION_SIGNING_KEY"
fi
