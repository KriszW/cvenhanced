# The test proxy of e2e/compose.yml, with its configuration baked in (no bind mount, so it also
# works when compose talks to a remote Docker daemon, as in CI).
FROM nginxinc/nginx-unprivileged:1.30.6-alpine3.24
COPY default.conf /etc/nginx/conf.d/default.conf
