# Two images from one file. The default target is the page, and compose
# builds the vw target for Vaultwarden. Base images are pinned by digest
# because their tags float.

FROM golang:1.27-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.su[m] ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app .
RUN mkdir -p /seed-data

FROM vaultwarden/server:1.38.0@sha256:56a42f2a8c00a9cdc4ba9e4bcbbe752799d2fa602544b380aa487ca1013ff950 AS upstream

# Vaultwarden's binary on the house base. It links the clients for every
# database it supports, so those libraries come along though only SQLite is used.
FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS vw
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates libssl3t64 libmariadb3 libpq5 && \
    rm -rf /var/lib/apt/lists/*
COPY --from=upstream /vaultwarden /vaultwarden
# The page's binary is the health check, since there's no curl here.
COPY --from=build /app /probe
COPY --from=build --chown=65532:65532 /seed-data /data
USER 65532:65532
VOLUME ["/data"]
ENV ROCKET_ADDRESS=0.0.0.0 ROCKET_PORT=8000 DATA_FOLDER=/data
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD ["/probe", "-probe", "http://127.0.0.1:8000/alive"]
ENTRYPOINT ["/vaultwarden"]

FROM scratch AS app
COPY --from=build /app /app
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app", "-healthcheck"]
EXPOSE 8000
ENV SHIP_LOGS=1
ENTRYPOINT ["/app"]
