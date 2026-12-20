# The build context is edge/, for health/. server.yml is baked in instead of
# bind mounted, for the reason in caddy/Dockerfile. The binary is static and
# comes out of the pinned upstream image.
FROM binwiederhier/ntfy:v2.38.4@sha256:921f9adcb8687d2e72904519b572f7dafdcba51fc37984d0df5466c88ec15559 AS ntfy

FROM golang:1.27-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
COPY health/main.go /src/health/main.go
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /health /src/health/main.go
RUN mkdir -p /empty

FROM scratch

COPY --from=ntfy /usr/bin/ntfy /usr/bin/ntfy
COPY --from=build /health /usr/bin/health

# The named volume mounts over this and takes its ownership from it, so a first
# run against an empty volume has a directory the app user can write into.
COPY --from=build --chown=65532:65532 /empty /var/lib/ntfy

COPY ntfy/server.yml /etc/ntfy/server.yml
USER 65532:65532
ENTRYPOINT ["ntfy"]
