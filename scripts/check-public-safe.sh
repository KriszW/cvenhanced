#!/usr/bin/env bash
# Anti-leak gate for open-source safety: fails if any tracked file or path introduces private
# domains, LAN IPs, internal hostnames/tooling, personal emails, or removed internal files.
# Invoked by scripts/check-structure.sh and CI.
#
# Modes:
#   ./scripts/check-public-safe.sh           scan repository tracked files and paths
#   ./scripts/check-public-safe.sh --stdin   validate piped text (e.g., commit message)
set -euo pipefail
cd "$(dirname "$0")/.."

readonly FORBIDDEN_CONTENT_RE='kriszw\.me|192\.168\.[0-9]{1,3}\.[0-9]{1,3}|\b(dockerboi|devbox|bigboi|pve|infisical|configservice|deploy-control|deploy-prod|deploy-ui|discordarr|eruptorr|cskobe|cliparrr|apex-industries|contextmeter|job-hunter|jobhunter|werdn[a-z0-9._-]*|werdnik|krisztian|shared_golang_infra|organizer\.md|\.mcp\.json|forgejo|project-organizer|jh_service_env)\b|C:\\projects\\|realms/homelab|@(gmail|yahoo|outlook|hotmail|proton|icloud)\.'
readonly APPROVED_HANDLE_RE='github\.com/KriszW/cvenhanced|KriszW@users\.noreply\.github\.com|Copyright \(c\) 2026 KriszW'

if [ "${1:-}" = "--stdin" ]; then
  input=$(cat)
  if printf '%s' "$input" | grep -iqE "$FORBIDDEN_CONTENT_RE"; then
    exit 1
  fi
  unapproved=$(printf '%s' "$input" | grep -iE 'kriszw' | grep -v -E "$APPROVED_HANDLE_RE" || true)
  [ -z "$unapproved" ] || exit 1
  exit 0
fi

[ $# -eq 0 ] || { echo "usage: $0 [--stdin]" >&2; exit 2; }

fail=0

# 1. Internal-only files that must never re-enter git.
forbidden_paths=(
  .mcp.json
  ORGANIZER.md
  .claude/skills
  scripts/devbox
  .forgejo
  scripts/forgejo.sh
)
for p in "${forbidden_paths[@]}"; do
  if [ -n "$(git ls-files -- "$p")" ]; then
    echo "FORBIDDEN internal path tracked in git: $p" >&2
    fail=1
  fi
done

# 2. Scan tracked text files for internal domains, IPs, tooling, and personal identifiers.
matches=$(
  git grep -n -I -i -E "$FORBIDDEN_CONTENT_RE" -- \
    ':(exclude)scripts/check-public-safe.sh' \
    ':(exclude)docs/general-rules.md' \
    ':(exclude)service/browser/src/validate.ts' \
    ':(exclude)service/browser/test/validate.test.ts' \
    ':(exclude)*.pdf' \
    ':(exclude)*.docx' \
    ':(exclude)*.png' \
    ':(exclude)*.jpg' \
    ':(exclude)*.ico' \
    ':(exclude)*.woff' \
    ':(exclude)*.woff2' \
    ':(exclude)*package-lock.json' \
    || true
)

if [ -n "$matches" ]; then
  echo "FORBIDDEN internal or personal reference(s) detected:" >&2
  printf '%s\n' "$matches" >&2
  fail=1
fi

# 3. Also catch unexpected occurrences of the public handle outside approved public locations.
kriszw_matches=$(
  git grep -n -I -i -E 'kriszw' -- \
    ':(exclude)scripts/check-public-safe.sh' \
    ':(exclude)docs/general-rules.md' \
    ':(exclude)*package-lock.json' \
    | grep -v -E "$APPROVED_HANDLE_RE" \
    || true
)

if [ -n "$kriszw_matches" ]; then
  echo "FORBIDDEN unapproved handle reference detected (use example.com or public github.com/KriszW/cvenhanced only):" >&2
  printf '%s\n' "$kriszw_matches" >&2
  fail=1
fi

if [ "$fail" = 0 ]; then
  echo "Public-safe check OK (zero private/personal references found)"
fi
exit "$fail"
