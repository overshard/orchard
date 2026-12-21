# Two images from one file. The default target is the page, and compose
# builds the vnc target for Brave and KasmVNC. Base images are pinned by
# digest because their tags float.

FROM golang:1.27-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.su[m] ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app .

# Brave from Brave's own apt repository and KasmVNC from its release page,
# both checked against a hash, on the house base.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS vnc
ADD --checksum=sha256:c85e85aa3d1783ffaa649ee8dbbc22af7f87192d304602d37e3018226b394788 \
    https://brave-browser-apt-release.s3.brave.com/brave-browser-archive-keyring.gpg \
    /usr/share/keyrings/brave-browser-archive-keyring.gpg
ADD --checksum=sha256:6ed957163275088a5ce52b525f82f145014e3289699d576ce26745a4249407f8 \
    https://github.com/kasmtech/KasmVNC/releases/download/v1.5.2/kasmvncserver_debian_trixie_1.5.2_amd64.deb \
    /tmp/kasmvncserver.deb
RUN chmod 644 /usr/share/keyrings/brave-browser-archive-keyring.gpg && \
    echo "deb [signed-by=/usr/share/keyrings/brave-browser-archive-keyring.gpg] https://brave-browser-apt-release.s3.brave.com/ stable main" \
        > /etc/apt/sources.list.d/brave-browser-release.list && \
    mv /etc/apt/sources.list.d/brave-browser-release.list /tmp/brave.list && \
    apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates && \
    mv /tmp/brave.list /etc/apt/sources.list.d/brave-browser-release.list && \
    apt-get update && \
    apt-get install -y --no-install-recommends \
        brave-browser /tmp/kasmvncserver.deb openbox socat x11-xserver-utils \
        fonts-liberation fonts-noto-core fonts-noto-color-emoji && \
    rm -rf /var/lib/apt/lists/* /tmp/kasmvncserver.deb && \
    groupadd -g 65532 browser && useradd -u 65532 -g 65532 -d /data -M browser && \
    mkdir -p /data && chown 65532:65532 /data
USER 65532:65532
ENV HOME=/data
VOLUME ["/data"]
COPY vnc/policies.json /etc/browser/policies.json
COPY vnc/rc.xml /etc/browser/rc.xml
COPY vnc/start.sh /usr/local/bin/start.sh
# The page's binary is the health check, since there's no curl here.
COPY --from=build /app /probe
EXPOSE 8000 9223
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD ["/probe", "-probe", "http://127.0.0.1:8000/"]
ENTRYPOINT ["/usr/local/bin/start.sh"]

FROM scratch AS app
COPY --from=build /app /app
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app", "-healthcheck"]
EXPOSE 8000
ENV SHIP_LOGS=1
ENTRYPOINT ["/app"]
