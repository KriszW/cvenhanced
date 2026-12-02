# The browser fetcher sidecar (D-25) on Node 24 Debian slim with Chromium only (no Firefox,
# WebKit, Xvfb/Mesa/LLVM, or desktop font/speech bundles from the 3.7 GB all-browsers image).
# Targets:
#   test     typecheck and the service's tests (scripts/test-all.sh step browser-test)
#   runtime  the service (default), as the image's non-root user `node`
FROM node:24.22.3-bookworm-slim AS base
ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
WORKDIR /app
COPY package.json package-lock.json ./
# Install Chromium's headless runtime libraries and Playwright's Chromium binary in one layer.
RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates \
        fonts-liberation \
        libasound2 \
        libatk-bridge2.0-0 \
        libatk1.0-0 \
        libatspi2.0-0 \
        libcairo2 \
        libcups2 \
        libdbus-1-3 \
        libdrm2 \
        libexpat1 \
        libfontconfig1 \
        libgbm1 \
        libglib2.0-0 \
        libnspr4 \
        libnss3 \
        libpango-1.0-0 \
        libx11-6 \
        libxcb1 \
        libxcomposite1 \
        libxdamage1 \
        libxext6 \
        libxfixes3 \
        libxkbcommon0 \
        libxrandr2 \
    && npm ci --omit=dev --ignore-scripts --no-audit --no-fund \
    && ./node_modules/.bin/playwright-core install --no-shell chromium \
    && rm -rf /ms-playwright/ffmpeg-* /var/lib/apt/lists/* /tmp/* /root/.npm /root/.cache \
    && chmod -R a+rX /ms-playwright

FROM base AS test
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY tsconfig.json ./
COPY src ./src
COPY test ./test
USER node
ENV HOME=/tmp NPM_CONFIG_UPDATE_NOTIFIER=false
CMD ["npm", "test"]

FROM base AS runtime
ENV NODE_ENV=production HOME=/tmp
COPY src ./src
USER node
EXPOSE 3000
CMD ["node", "src/main.ts"]
