# server.yml is baked in rather than bind mounted, for the reason in
# edge/caddy/Dockerfile. The binary comes out of the upstream image the same
# way caddy's does.
FROM binwiederhier/ntfy:v2.36.0@sha256:fb48c413eb11d50339962b5d62cddce0f800e7f77c626d638a7c20cb7e9c4465 AS ntfy

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

# curl is for the compose health check and nothing else.
RUN apt-get update && \
    apt-get install -y --no-install-recommends curl && \
    rm -rf /var/lib/apt/lists/*

COPY --from=ntfy /usr/bin/ntfy /usr/bin/ntfy

# The named volume mounts over this and takes its ownership from it, so a first
# run against an empty volume has a directory the app user can write into.
RUN mkdir -p /var/lib/ntfy && chown 65532:65532 /var/lib/ntfy

COPY server.yml /etc/ntfy/server.yml
USER 65532:65532
ENTRYPOINT ["ntfy"]
