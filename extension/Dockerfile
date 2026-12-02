# syntax=docker/dockerfile:1
# The extension's checks in containers (general rules §14). Build context: the repository root,
# because the generated API types come from service/api/openapi.yaml.
#
#   Lint, types, generated types, unit tests, build and package (node 24):
#     docker build -f extension/Dockerfile --target ci -t cve-extension-ci .
#   Browser tests (the pinned Playwright image), against a backend the container can reach:
#     docker build -f extension/Dockerfile --target e2e -t cve-extension-e2e .
#     docker run --rm --init --ipc=host -e E2E_BACKEND_URL=http://host.docker.internal:8494 cve-extension-e2e
#
# See extension/README.md ("Commands") for the backend those browser tests need.

FROM node:24.22.3-alpine3.23 AS deps
WORKDIR /repo/extension
COPY extension/package.json extension/package-lock.json ./
RUN npm ci --no-audit --no-fund

FROM deps AS ci
COPY service/api/openapi.yaml /repo/service/api/openapi.yaml
COPY extension/ ./
RUN npm run check:api \
 && npm run lint \
 && npm run typecheck \
 && npm test \
 && npm run build \
 && npm run package

# The Playwright version here must match @playwright/test in package.json.
FROM mcr.microsoft.com/playwright:v1.65.1-noble AS e2e
WORKDIR /repo/extension
COPY extension/package.json extension/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY service/api/openapi.yaml /repo/service/api/openapi.yaml
COPY extension/ ./
ENV CI=1
# The browser-test build reads E2E_BACKEND_URL for its host permission, so it builds at run time.
CMD ["npm", "run", "e2e"]
