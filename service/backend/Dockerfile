# The cvenhanced backend image: one static binary on Alpine 3.23 (nonroot, with Poppler pdftotext
# for CV PDF extraction) and its committed configuration in /app/config. Build context: service/backend.
#
# Configuration and secrets at run time: service/backend/README.md, "Running the image".

FROM golang:1.26.5-alpine3.23 AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /out/server ./cmd/server
# The blob store's folder (storage.path) for uploaded files: the local stack mounts a volume here,
# which starts with this folder's owner and mode. Sticky and writable by all, because on Linux the
# stack runs the backend as the secrets folder's owner instead of nonroot.
RUN mkdir -p /out/data/blobs && chmod 1777 /out/data/blobs

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
RUN apk add --no-cache poppler-utils ca-certificates tzdata && \
    addgroup -g 65532 -S nonroot && \
    adduser -u 65532 -S -G nonroot -h /nonexistent -s /sbin/nologin nonroot
WORKDIR /app
COPY --from=build /out/server /app/server
COPY config/ /app/config/
COPY --from=build --chown=65532:65532 /out/data /data
ENV SERVICE_STORAGE_PATH=/data/blobs
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=3 CMD ["/app/server", "healthcheck"]
ENTRYPOINT ["/app/server"]
