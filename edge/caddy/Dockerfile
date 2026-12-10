# The Caddyfile is baked in rather than bind mounted, since the Docker CLI in
# webdev talks to the host's daemon, which resolves a source path against its
# own filesystem and mounts it empty instead of failing.
#
# Stock Caddy built from source, static, so it runs on Debian as is.
FROM golang:1.27-trixie@sha256:ca6998586c00a2d9337f4ba25f3548ca39a5973b3f15e3d8353ed46fbb330fa2 AS build

ARG CADDY_VERSION=v2.11.9
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOBIN=/ go install github.com/caddyserver/caddy/v2/cmd/caddy@${CADDY_VERSION} && \
    /caddy version

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

# curl is for the compose health check and nothing else.
RUN apt-get update && \
    apt-get install -y --no-install-recommends curl && \
    rm -rf /var/lib/apt/lists/*

COPY --from=build /caddy /usr/bin/caddy
COPY Caddyfile /etc/caddy/Caddyfile
# A Caddyfile that doesn't parse fails the build here, not the running edge.
RUN caddy adapt --config /etc/caddy/Caddyfile --adapter caddyfile > /dev/null

ENV XDG_CONFIG_HOME=/config XDG_DATA_HOME=/data
USER 65532:65532
CMD ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
