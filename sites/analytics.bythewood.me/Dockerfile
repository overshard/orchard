# Build context is this directory alone: the site is its own Go module with its
# own copy of web/. Base images are pinned by digest because :1-debian floats.

# Typst is copied into the runtime image rather than discarded after the build,
# because a report covers an arbitrary date range over a table that keeps
# growing, so there is nothing finite to precompile. See typst.go.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS typst
ARG TYPST_VERSION=0.14.0
ARG TYPST_SHA256=99816d2982de08d2b091bac56b59b2faa523a10e1378ad3cdd68e35b8eb74b3d
RUN apt-get update && \
    apt-get install -y --no-install-recommends curl ca-certificates tar xz-utils && \
    rm -rf /var/lib/apt/lists/* && \
    curl -fsSL -o /tmp/typst.tar.xz \
      "https://github.com/typst/typst/releases/download/v${TYPST_VERSION}/typst-x86_64-unknown-linux-musl.tar.xz" && \
    echo "${TYPST_SHA256}  /tmp/typst.tar.xz" | sha256sum -c - && \
    tar -xJf /tmp/typst.tar.xz -C /tmp && \
    mv /tmp/typst-x86_64-unknown-linux-musl/typst /usr/local/bin/typst

FROM oven/bun:1-debian@sha256:3dddea58e1f8f2240eca906b023fedb944f9a8352515a35309fd0c879fe00aaa AS frontend
WORKDIR /src
# bunfig.toml has to arrive before install runs, or install.peer = false
# silently does nothing.
COPY frontend/package.json frontend/bun.lock frontend/bunfig.toml ./
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --frozen-lockfile
COPY frontend/ ./
RUN bun run build

# Its own stage so a CSS change does not re-download and rebuild 10MB of
# Natural Earth topojson, which is the only build step that fetches content.
FROM oven/bun:1-debian@sha256:3dddea58e1f8f2240eca906b023fedb944f9a8352515a35309fd0c879fe00aaa AS maps
WORKDIR /src
COPY frontend/package.json frontend/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --frozen-lockfile
COPY frontend/scripts/ ./scripts/
RUN bun run scripts/build_maps.js

# PNG, not SVG, since no social platform accepts image/svg+xml for og:image.
# Geist comes out of the frontend stage's node_modules because @fontsource ships
# woff2 only and Typst reads TrueType.
FROM typst AS card
COPY --from=frontend /src/node_modules/geist/dist/fonts/geist-sans /fonts/geist-sans
COPY typst/card.typ /card.typ
RUN typst compile --format png --ppi 72 --font-path /fonts/geist-sans /card.typ /card.png

FROM golang:1.27-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src

# The bracket glob makes go.sum optional, since a plain COPY go.sum fails the
# build outright for a module with no third party dependency.
COPY go.mod go.su[m] ./
COPY web/ ./web/
COPY ntfy/ ./ntfy/
COPY suite/ ./suite/
COPY *.go ./
COPY templates/ ./templates/
COPY reports/ ./reports/
# -tags embed reads build/ at compile time, so everything the site serves has to
# land here before the compile below, the card included.
COPY --from=frontend /build/dist ./build/dist
COPY --from=card /card.png ./build/dist/og/card.png
COPY --from=maps /build/static_maps ./build/static_maps
# CGO off, since modernc.org/sqlite is SQLite transpiled to Go rather than bound
# to it, so the binary is static and needs no libc.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -tags embed -trimpath -ldflags="-s -w" \
    -o /app .

# The fonts the reports ask for and the CA roots, taken from Debian's packages.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS files
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      ca-certificates \
      fonts-jetbrains-mono \
      fonts-dejavu \
      fonts-liberation \
      && rm -rf /var/lib/apt/lists/* && \
    mkdir -p /empty

FROM scratch

COPY --from=files /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=files /usr/share/fonts /usr/share/fonts
COPY --from=typst /usr/local/bin/typst /usr/local/bin/typst
COPY --from=build /app /app
# Typst resolves absolute paths in the generated source against SITE_ROOT, so it
# doubles as the fence on what a compile is allowed to read.
WORKDIR /srv
COPY reports/ /srv/reports/

ENV SITE_DATA=/data
ENV SITE_ROOT=/srv
# typst.go finds typst on PATH, and typst finds the fonts here.
ENV PATH=/usr/local/bin
ENV TYPST_FONT_PATHS=/usr/share/fonts

# Docker seeds a fresh volume from the image path it mounts over and carries
# its ownership, so /data has to belong to the app user here.
COPY --from=files --chown=65532:65532 /empty /data
VOLUME ["/data"]

USER 65532:65532

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app", "-healthcheck"]

EXPOSE 8000
ENV SHIP_LOGS=1
ENTRYPOINT ["/app"]
