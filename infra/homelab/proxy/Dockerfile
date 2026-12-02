# The `proxy` image: the stack's only published port (infra/homelab/compose.yml and compose.prod.yml).
# Configuration is baked in, so the image also runs where the checkout cannot be bind-mounted (CI).
FROM nginxinc/nginx-unprivileged:1.30.6-alpine3.24
COPY nginx.conf /etc/nginx/nginx.conf
COPY security-headers.conf /etc/nginx/cve/security-headers.conf
COPY upstreams.conf /etc/nginx/cve/upstreams.conf
COPY site/ /etc/nginx/cve/site/
COPY unavailable.html /usr/share/nginx/cve/unavailable.html
COPY bin/40-cve-proxy-env.sh /docker-entrypoint.d/40-cve-proxy-env.sh
COPY bin/cvenhanced-reload /usr/local/bin/cvenhanced-reload
USER root
RUN mkdir -p /tmp/cve-proxy \
    && chmod 1777 /tmp/cve-proxy \
    && chmod -R a+rX /etc/nginx /usr/share/nginx/cve \
    && chmod 0755 /docker-entrypoint.d/40-cve-proxy-env.sh /usr/local/bin/cvenhanced-reload
USER 101
HEALTHCHECK --interval=5s --timeout=3s --start-period=10s --retries=6 \
    CMD wget -q -O /dev/null http://127.0.0.1:8081/healthz || exit 1
