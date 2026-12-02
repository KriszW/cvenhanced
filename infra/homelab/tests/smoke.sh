#!/usr/bin/env bash
# Smoke test of a running cvenhanced stack (infra/homelab/compose.yml): what a user and the browser
# extension see through the proxy, and what must stay out of reach. Never prints secret values.
#
# Usage (Git Bash on Windows, bash elsewhere), from anywhere, while the stack runs:
#   infra/homelab/tests/smoke.sh
# scripts/stack.ps1 and scripts/stack.sh run it after `up` and as `smoke`.
#
# Environment:
#   CVE_PORT           the proxy's host port (default 8480)
#   CVE_PROJECT        the compose project (default cvenhanced), for the network checks
#   SMOKE_VIA_NETWORK  1: send requests from a throwaway curl container on the edge network
#                      to http://proxy:8080 instead of host port (CI)
#   SMOKE_SKIP_DOCKER  1: skip checks that need Docker (network isolation, Gotenberg)
#   SMOKE_OIDC_E2E     1: also exercise first-run IdP setup -> OIDC login -> /api/v1/me -> logout
#                      (use only on throwaway stacks, since setup creates an account)
#   CVE_AI_PROVIDER    when set, /api/v1/info must name this AI provider
set -euo pipefail

readonly CURL_IMAGE=curlimages/curl:8.23.0
port="${CVE_PORT:-8480}"
project="${CVE_PROJECT:-cvenhanced}"
export MSYS_NO_PATHCONV=1

if [ "${SMOKE_VIA_NETWORK:-0}" = 1 ]; then
    base=http://proxy:8080
    origin_header=http://proxy:8080
    run_curl() { docker run --rm -i --network "${project}_edge" "$CURL_IMAGE" "$@"; }
else
    base="http://localhost:$port"
    origin_header="http://localhost:$port"
    run_curl() { curl --resolve "localhost:${port}:127.0.0.1" "$@"; }
fi

passed=0
failed=0
ok() {
    echo "ok    $1"
    passed=$((passed + 1))
}
bad() {
    echo "FAIL  $1"
    failed=$((failed + 1))
}

# request METHOD PATH [curl options...]: sets status, headers and body.
status="" headers="" body=""
request() {
    local method=$1 path=$2 out
    shift 2
    if ! out=$(run_curl -sS -i --max-time 20 -X "$method" "$@" "$base$path" 2>&1 | tr -d '\r'); then
        status=000 headers="" body=""
        return 0
    fi
    local head="${out%%$'\n\n'*}"
    status=$(awk 'NR == 1 { print $2 }' <<< "$head")
    headers=$(sed -n '2,$p' <<< "$head")
    if [[ $out == *$'\n\n'* ]]; then body="${out#*$'\n\n'}"; else body=""; fi
}
header() { grep -i "^$1:" <<< "$headers" | head -n 1 | cut -d: -f2- | sed 's/^ *//' || true; }
body_has() { grep -Eq -- "$1" <<< "$body"; }
contains() { [[ $1 == *"$2"* ]]; }
starts_with() { [[ $1 == "$2"* ]]; }
no_version() { ! grep -q '[0-9]' <<< "$1"; }

check() {
    local description=$1
    shift
    if "$@"; then ok "$description"; else bad "$description"; fi
}

expect_status() {
    if [ "$status" = "$1" ]; then ok "$2"; else bad "$2 (status $status, want $1)"; fi
}

# Wait briefly for proxy + backend readiness.
for _ in $(seq 1 30); do
    request GET /api/v1/info
    [ "$status" = 200 ] && break
    sleep 1
done

echo "== through the proxy ($base)"

request GET /
expect_status 200 "GET / answers the web app"
check "GET / is HTML" starts_with "$(header content-type)" text/html

csp=$(header content-security-policy)
if [[ $csp == *"frame-ancestors 'none'"* && $csp == *"script-src 'self';"* && $csp == *"object-src 'none'"* ]]; then
    ok "Content-Security-Policy: own scripts only, no framing"
else
    bad "Content-Security-Policy: own scripts only, no framing (got '$csp')"
fi
check "X-Content-Type-Options: nosniff" test "$(header x-content-type-options)" = nosniff
check "X-Frame-Options: DENY" test "$(header x-frame-options)" = DENY
check "Referrer-Policy is set" test -n "$(header referrer-policy)"
check "Permissions-Policy is set" contains "$(header permissions-policy)" "camera=()"
check "no server version" no_version "$(header server)"

request GET /api/v1/info
expect_status 200 "GET /api/v1/info"
if starts_with "$(header content-type)" application/json && body_has '"name": *"cvenhanced"'; then
    ok "info is JSON with name cvenhanced"
else
    bad "info is JSON with name cvenhanced"
fi
if [ -n "${CVE_AI_PROVIDER:-}" ]; then
    check "info: the AI gateway runs on $CVE_AI_PROVIDER" body_has "\"ai_provider\": *\"$CVE_AI_PROVIDER\""
fi
check "API answers carry the security headers" contains "$(header content-security-policy)" "frame-ancestors 'none'"

login_enabled=0
if body_has '"login_enabled": *true'; then
    login_enabled=1
    ok "info: login_enabled on"
    check "info: owner_mode off when OIDC is enabled" body_has '"owner_mode": *false'
else
    check "info: owner_mode on" body_has '"owner_mode": *true'
fi

json=(-H 'Content-Type: application/json' --data-binary '{}')
request POST /api/v1/tokens -H 'Origin: http://foreign.example.invalid' "${json[@]}"
expect_status 403 "POST from a foreign Origin is refused"
check "refusal is ORIGIN_NOT_ALLOWED" body_has '"status_name": *"ORIGIN_NOT_ALLOWED"'

if [ "$login_enabled" = 1 ]; then
    request GET /api/v1/me
    expect_status 401 "GET /api/v1/me unauthenticated answers 401"
    check "refusal is LOGIN_REQUIRED" body_has '"status_name": *"LOGIN_REQUIRED"'

    request POST /api/v1/tokens -H "Origin: $origin_header" -H 'Content-Type: application/json' --data-binary '{"name":"smoke"}'
    expect_status 401 "POST from own Origin without session requires login (401)"
    check "unauthenticated POST refusal is LOGIN_REQUIRED" body_has '"status_name": *"LOGIN_REQUIRED"'

    request GET /idp/.well-known/openid-configuration
    expect_status 200 "GET /idp/.well-known/openid-configuration"
    check "discovery returns JSON with issuer and S256 PKCE" body_has '"code_challenge_methods_supported": *\["S256"\]'
    check "IdP responses carry proxy security headers" contains "$(header content-security-policy)" "frame-ancestors 'none'"

    request GET /idp/jwks.json
    expect_status 200 "GET /idp/jwks.json"
    check "JWKS returns RS256 public key" body_has '"alg": *"RS256"'

    request GET /api/auth/login
    expect_status 302 "GET /api/auth/login starts OIDC flow"
    auth_loc=$(header location)
    check "OIDC authorize redirect targets /idp/authorize" contains "$auth_loc" "/idp/authorize"

    for path in /idp/healthz /idp/readyz /idp/metrics /idp/../metrics; do
        request GET "$path" --path-as-is
        expect_status 404 "GET $path is blocked by proxy (404)"
    done

    if [ "${SMOKE_OIDC_E2E:-0}" = 1 ]; then
        echo "== OIDC end-to-end setup/login/logout smoke"
        # shellcheck disable=SC2016 # executed inside sh -s sub-container or sub-shell
        oidc_script='
set -eu
unset MSYS_NO_PATHCONV 2>/dev/null || true
jar=$(mktemp)
hdr=$(mktemp)
trap '\''rm -f "$jar" "$hdr"'\'' EXIT
base_url="$1"
origin="$2"
resolve_opt="$3"
do_curl() {
    if [ -n "$resolve_opt" ]; then
        curl -sS --max-time 20 --resolve "$resolve_opt" "$@"
    else
        curl -sS --max-time 20 "$@"
    fi
}
do_curl -D "$hdr" -c "$jar" "$base_url/api/auth/login" >/dev/null
auth_url=$(tr -d "\r" < "$hdr" | awk "/^[Ll]ocation:/ {print \$2}")
[ -n "$auth_url" ] || { echo "missing authorize redirect"; exit 1; }
html=$(do_curl -b "$jar" -c "$jar" "$auth_url")
printf "%s" "$html" | grep -qi "<script" && { echo "forbidden inline script in IdP HTML"; exit 1; }
csrf=$(printf "%s" "$html" | grep -oE "name=\"csrf_token\" value=\"[^\"]+\"" | head -n 1 | cut -d\" -f4)
[ -n "$csrf" ] || { echo "missing csrf_token in authorize form"; exit 1; }
extract_hidden() {
    printf "%s" "$html" | grep -oE "name=\"$1\" value=\"[^\"]*\"" | head -n 1 | cut -d\" -f4 || true
}
client_id=$(extract_hidden client_id)
redirect_uri=$(extract_hidden redirect_uri)
response_type=$(extract_hidden response_type)
scope=$(extract_hidden scope)
state=$(extract_hidden state)
nonce=$(extract_hidden nonce)
challenge=$(extract_hidden code_challenge)
method=$(extract_hidden code_challenge_method)

setup_code=$(do_curl -w "\n%{http_code}" -b "$jar" -c "$jar" -L \
    --data-urlencode "csrf_token=$csrf" \
    --data-urlencode "has_auth=1" \
    --data-urlencode "client_id=$client_id" \
    --data-urlencode "redirect_uri=$redirect_uri" \
    --data-urlencode "response_type=$response_type" \
    --data-urlencode "scope=$scope" \
    --data-urlencode "state=$state" \
    --data-urlencode "nonce=$nonce" \
    --data-urlencode "code_challenge=$challenge" \
    --data-urlencode "code_challenge_method=$method" \
    --data-urlencode "username=smokeadmin" \
    --data-urlencode "display_name=Smoke Admin" \
    --data-urlencode "password=SmokePass12345" \
    --data-urlencode "confirm_password=SmokePass12345" \
    "$base_url/idp/setup" | tail -n 1)
[ "$setup_code" = "200" ] || { echo "setup callback status=$setup_code"; exit 1; }

me_json=$(do_curl -b "$jar" -c "$jar" "$base_url/api/v1/me")
printf "%s" "$me_json" | grep -q "\"auth_method\":\"session\"" || { echo "unexpected /api/v1/me body=$me_json"; exit 1; }

logout_json=$(do_curl -b "$jar" -c "$jar" -X POST -H "Origin: $origin" "$base_url/api/auth/logout")
logout_url=$(printf "%s" "$logout_json" | sed -n "s/.*\"logoutUrl\":\"\([^\"]*\)\".*/\1/p")
if [ -n "$logout_url" ]; then
    do_curl -b "$jar" -c "$jar" -L "$logout_url" >/dev/null
fi
after_code=$(do_curl -w "\n%{http_code}" -b "$jar" "$base_url/api/v1/me" | tail -n 1)
[ "$after_code" = "401" ] || { echo "expected 401 after logout, got $after_code"; exit 1; }
'
        if [ "${SMOKE_VIA_NETWORK:-0}" = 1 ]; then
            if docker run --rm -i --network "${project}_edge" "$CURL_IMAGE" sh -s -- "$base" "$origin_header" "" <<< "$oidc_script"; then
                ok "OIDC setup -> callback -> /api/v1/me -> logout round-trip"
            else
                bad "OIDC setup -> callback -> /api/v1/me -> logout round-trip"
            fi
        else
            if sh -s -- "$base" "$origin_header" "localhost:${port}:127.0.0.1" <<< "$oidc_script"; then
                ok "OIDC setup -> callback -> /api/v1/me -> logout round-trip"
            else
                bad "OIDC setup -> callback -> /api/v1/me -> logout round-trip"
            fi
        fi
    fi
else
    request GET /api/v1/me
    expect_status 200 "GET /api/v1/me without Origin acts as the owner (local-owner mode)"
    check "me: auth_method owner_mode" body_has '"auth_method": *"owner_mode"'

    for origin in "http://localhost:$port" "http://127.0.0.1:$port"; do
        request POST /api/v1/tokens -H "Origin: $origin" "${json[@]}"
        expect_status 400 "POST from the app's own origin $origin passes the Origin check"
    done
fi

request GET /api/v1/no-such-thing
expect_status 404 "an unknown API path answers 404"
if starts_with "$(header content-type)" application/json && body_has '"status_code": *1404' &&
    body_has '"status_name": *"NOT_FOUND"' && body_has '"trace_id": *"[^"]+"'; then
    ok "404 is the API's error shape with a trace_id"
else
    bad "404 is the API's error shape with a trace_id"
fi

request POST /api/v1/tokens -H 'Content-Type: application/json' -H 'Expect:' --data-binary @- \
    < <(head -c $((11 * 1024 * 1024)) /dev/zero | tr '\0' 'a')
expect_status 413 "a body over 10 MB is refused by the proxy"
check "413 is the API's error shape" body_has '"status_name": *"PAYLOAD_TOO_LARGE"'

for path in /metrics /healthz /readyz /api/../metrics /api/v1/../../metrics; do
    request GET "$path" --path-as-is
    if [ "$status" != 200 ] || ! body_has '^# (HELP|TYPE) '; then
        if [ "$status" = 404 ]; then ok "GET $path: 404, not the backend's"; else bad "GET $path: 404, not the backend's (status $status)"; fi
    else
        bad "GET $path leaks the backend's metrics"
    fi
done

request GET / -H 'Host: rebinding.example'
expect_status 421 "an unknown Host name is refused (DNS rebinding)"

request DELETE /
expect_status 403 "only GET and HEAD reach the web app"

if [ "${SMOKE_SKIP_DOCKER:-0}" = 1 ] || ! command -v docker > /dev/null 2>&1; then
    echo "== network checks skipped"
else
    echo "== networks of project $project"
    container() {
        docker ps -q --filter "label=com.docker.compose.project=$project" \
            --filter "label=com.docker.compose.service=$1" | head -n 1
    }
    proxy=$(container proxy)
    if [ -z "$proxy" ]; then
        bad "the proxy container of project $project runs"
    else
        expected_edge=(backend frontend)
        if [ -n "$(container idp)" ]; then
            expected_edge+=(idp)
        fi
        for name in "${expected_edge[@]}"; do
            if docker exec "$proxy" getent hosts "$name" > /dev/null 2>&1; then
                ok "the proxy reaches $name"
            else
                bad "the proxy reaches $name"
            fi
        done
        for name in postgres gotenberg db-bootstrap browser; do
            if docker exec "$proxy" getent hosts "$name" > /dev/null 2>&1; then
                bad "the proxy cannot reach $name"
            else
                ok "the proxy cannot reach $name"
            fi
        done
    fi
    health=$(docker run --rm --network "${project}_render" "$CURL_IMAGE" -fsS --max-time 10 \
        http://gotenberg:3000/health 2>&1 || true)
    if [[ $health == *'"status":"up"'* ]]; then
        ok "Gotenberg answers its health check on the render network"
    else
        bad "Gotenberg answers its health check on the render network"
    fi
    if docker run --rm --network "${project}_edge" "$CURL_IMAGE" -sS --max-time 5 \
        -o /dev/null http://gotenberg:3000/health > /dev/null 2>&1; then
        bad "Gotenberg is not reachable from the edge network"
    else
        ok "Gotenberg is not reachable from the edge network"
    fi
    browser_health=$(docker run --rm --network "${project}_scrape" "$CURL_IMAGE" -fsS --max-time 10 \
        http://browser:3000/healthz 2>&1 || true)
    if [[ $browser_health == *'"status":"ok"'* ]]; then
        ok "browser sidecar answers its health check on the scrape network"
    else
        bad "browser sidecar answers its health check on the scrape network"
    fi
    if docker run --rm --network "${project}_edge" "$CURL_IMAGE" -sS --max-time 5 \
        -o /dev/null http://browser:3000/healthz > /dev/null 2>&1; then
        bad "browser sidecar is not reachable from the edge network"
    else
        ok "browser sidecar is not reachable from the edge network"
    fi
fi

echo "smoke: $passed passed, $failed failed"
[ "$failed" = 0 ]
