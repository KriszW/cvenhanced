# The CVEnhanced web app: the Vite build, served by unprivileged nginx on port 8080.
# Build context: service/frontend.
#   docker build --build-arg VERSION=<v> --build-arg COMMIT=<sha> -t cvenhanced-frontend:<tag> service/frontend
# Contract with the local stack (infra): service "frontend", port 8080, behind the proxy that sends
# /api/* to the backend and everything else here; GET /healthz answers 200.

FROM node:24.22.3-alpine3.24 AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY index.html tsconfig.json tsconfig.app.json tsconfig.node.json tsconfig.test.json vite.config.ts vite.proxy.ts ./
COPY public ./public
COPY src ./src
ARG VERSION=dev
ARG COMMIT=unknown
ENV VITE_APP_VERSION=${VERSION} VITE_APP_COMMIT=${COMMIT}
RUN npx vite build

FROM nginxinc/nginx-unprivileged:1.30.6-alpine3.24
COPY nginx/default.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
