# The `db-bootstrap` image: the one-shot, idempotent database bootstrap (bootstrap.sh) on the same
# PostgreSQL image as the `postgres` service, so its psql matches the server.
FROM postgres:18.7-alpine3.23
COPY --chmod=0755 bootstrap.sh /usr/local/bin/cve-db-bootstrap
USER postgres
ENTRYPOINT ["/usr/local/bin/cve-db-bootstrap"]
