# The browser tests in a container. Build context: service/frontend (the tests read the app's
# message files from src/):
#   docker build -f e2e/Dockerfile -t cvenhanced-frontend-e2e:dev service/frontend
#   docker run --rm -e E2E_BASE_URL=<stack url> cvenhanced-frontend-e2e:dev
# The image's Playwright version must equal @playwright/test in e2e/package.json.
FROM mcr.microsoft.com/playwright:v1.65.1-noble
WORKDIR /work/e2e
COPY e2e/package.json e2e/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY e2e/ ./
COPY src/ /work/src/
ENV CI=1
CMD ["npx", "playwright", "test"]
