#!/usr/bin/env bash
# Builds and pushes the release images for CVEnhanced, tagged by commit SHA and outputting
# immutable @sha256 digests for downstream deployment manifests.
#
#   infra/homelab/deploy/push-images.sh build <commit> [<image> ...]
#   infra/homelab/deploy/push-images.sh push <commit>
#   infra/homelab/deploy/push-images.sh clean <commit>
#
# Environment (values never printed):
#   push:  REGISTRY             registry host
#          REGISTRY_NAMESPACE   namespace (e.g. owner/cvenhanced)
#          REGISTRY_PUSH_USER   registry user
#          REGISTRY_PUSH_TOKEN  package write token (REGISTRY_TOKEN)
#          GITHUB_OUTPUT        optional: "<name>=<ref>" lines appended for the deploy job
set -euo pipefail

usage() { echo "usage: push-images.sh build|push|clean <commit> [<image> ...]" >&2; exit 2; }
[ "$#" -ge 2 ] || usage
mode="$1"
sha="$2"
shift 2
[[ $sha =~ ^[0-9a-f]{40}$ ]] || { echo "::error::not a full commit id: ${sha:0:60}" >&2; exit 2; }

root="$(cd "$(dirname "$0")/../../.." && pwd)"
names=(backend frontend proxy db-bootstrap browser)

context() {
    case "$1" in
        backend) echo service/backend ;;
        idp) echo service/idp ;;
        frontend) echo service/frontend ;;
        proxy) echo infra/homelab/proxy ;;
        db-bootstrap) echo infra/homelab/db-bootstrap ;;
        browser) echo service/browser ;;
        *) echo "::error::not an image of the stack: $1" >&2; exit 2 ;;
    esac
}

local_ref() { echo "cvenhanced-deliver/$1:$sha"; }

case "$mode" in
    build)
        [ "$#" -gt 0 ] || set -- "${names[@]}"
        for name in "$@"; do
            ctx="$(context "$name")"
            extra=()
            if [ "$name" = backend ]; then
                extra=(--build-arg "VERSION=$sha" --build-arg "COMMIT=$sha")
            elif [ "$name" = frontend ]; then
                extra=(--build-arg "VERSION=$sha" --build-arg "COMMIT=$sha")
            elif [ "$name" = browser ]; then
                extra=(--target runtime)
            fi
            echo "--- build $name ($ctx)" >&2
            docker build -q --label "org.opencontainers.image.revision=$sha" ${extra[@]+"${extra[@]}"} \
                -t "$(local_ref "$name")" "$root/$ctx" > /dev/null
        done
        echo "built: $*" >&2
        ;;
    push)
        [ "$#" -eq 0 ] || usage
        missing=()
        for var in REGISTRY REGISTRY_NAMESPACE REGISTRY_PUSH_USER REGISTRY_PUSH_TOKEN; do
            [ -n "${!var:-}" ] || missing+=("$var")
        done
        [ "${#missing[@]}" -eq 0 ] || { echo "::error::not set: ${missing[*]}" >&2; exit 1; }
        DOCKER_CONFIG="$(mktemp -d)"
        export DOCKER_CONFIG
        pushed=()
        cleanup() {
            docker logout "$REGISTRY" > /dev/null 2>&1 || true
            rm -rf "$DOCKER_CONFIG"
            for ref in ${pushed[@]+"${pushed[@]}"}; do docker image rm "$ref" > /dev/null 2>&1 || true; done
        }
        trap cleanup EXIT
        printf '%s' "$REGISTRY_PUSH_TOKEN" | docker login "$REGISTRY" -u "$REGISTRY_PUSH_USER" --password-stdin > /dev/null
        for name in "${names[@]}"; do
            repo="$REGISTRY/$REGISTRY_NAMESPACE/$name"
            docker tag "$(local_ref "$name")" "$repo:$sha"
            pushed+=("$repo:$sha")
            digest="$(docker push "$repo:$sha" | grep -oE 'digest: sha256:[0-9a-f]{64}' | tail -n1 | cut -c9-)"
            [ -n "$digest" ] || { echo "::error::no digest for $repo:$sha after the push" >&2; exit 1; }
            echo "$name=$repo@$digest"
            [ -z "${GITHUB_OUTPUT:-}" ] || echo "$name=$repo@$digest" >> "$GITHUB_OUTPUT"
        done
        ;;
    clean)
        [ "$#" -eq 0 ] || usage
        for name in "${names[@]}"; do docker image rm "$(local_ref "$name")" > /dev/null 2>&1 || true; done
        ;;
    *) usage ;;
esac
