# The binary is static and comes out of the pinned upstream image. The config
# and credentials are in the orchard-cloudflared volume, not in here.
FROM cloudflare/cloudflared:2026.12.0@sha256:cfe98613e211b393c5dd7dfd7adc4d302a16d87d7601b5f193edf343cc1e0254 AS cloudflared

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS build
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/*
RUN mkdir -p /empty

FROM scratch

COPY --from=cloudflared /usr/local/bin/cloudflared /usr/local/bin/cloudflared
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

# 65532 and /home/nonroot match the upstream image, since the files in the
# volume are owned by that uid and `tunnel login` writes under that home.
COPY --from=build --chown=65532:65532 /empty /home/nonroot
ENV HOME=/home/nonroot
USER 65532:65532
WORKDIR /home/nonroot

ENV NO_AUTOUPDATE=true
ENTRYPOINT ["cloudflared"]
CMD ["version"]
