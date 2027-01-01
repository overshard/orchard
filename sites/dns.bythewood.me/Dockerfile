# One image for the site and its fronts, which run it with -dot and -wg. Templates
# are compiled in, so it needs nothing beside it but the CA bundle for fetching
# the lists and talking to Let's Encrypt and Cloudflare.
FROM golang:1.27-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.su[m] ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app .

RUN mkdir -p /seed-data /seed-tls /seed-acme

FROM scratch
COPY --from=build /app /app
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
EXPOSE 8000 8053/udp 8053 8853

# A fresh volume copies these directories' owner, so both are writable by
# 65532 without a chown.
COPY --from=build --chown=65532:65532 /seed-data /data
COPY --from=build --chown=65532:65532 /seed-tls /tls
COPY --from=build --chown=65532:65532 /seed-acme /acme
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app", "-healthcheck"]
ENV SHIP_LOGS=1
ENTRYPOINT ["/app"]
