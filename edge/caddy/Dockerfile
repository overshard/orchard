# The build context is edge/, for health/. The Caddyfile is baked in instead of
# bind mounted, since a Docker CLI talking to a daemon on another filesystem
# gets the source path mounted empty instead of an error.
#
# Stock Caddy built from source, static, so it runs on scratch as is.
FROM golang:1.27-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build

ARG CADDY_VERSION=v2.11.9
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOBIN=/ go install github.com/caddyserver/caddy/v2/cmd/caddy@${CADDY_VERSION} && \
    /caddy version

COPY health/main.go /src/health/main.go
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /health /src/health/main.go

COPY caddy/Caddyfile /etc/caddy/Caddyfile
# A Caddyfile that doesn't parse fails the build here, not the running edge.
RUN /caddy adapt --config /etc/caddy/Caddyfile --adapter caddyfile > /dev/null

FROM scratch

COPY --from=build /caddy /usr/bin/caddy
COPY --from=build /health /usr/bin/health
COPY caddy/Caddyfile /etc/caddy/Caddyfile

ENV XDG_CONFIG_HOME=/config XDG_DATA_HOME=/data
USER 65532:65532
CMD ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
