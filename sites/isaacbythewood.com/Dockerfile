# Build context is this directory alone: the site is its own Go module with its
# own copy of web/. Base images are pinned by digest because :1-debian floats.

FROM debian:trixie-slim@sha256:62bd423aeee912639ca8ee681c2b762cb3e25137e0a92b20be455898a9f034ad AS typst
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

# Its own stage because both the frontend build and the card need node_modules,
# and having the card read it out of the frontend stage would be a cycle.
FROM oven/bun:1-debian@sha256:93d5032fe06d163427822dc1598f420363759bb18155c9cc90eb1be05a64a19e AS deps
WORKDIR /src
# bunfig.toml has to arrive before install runs, or install.peer = false
# silently does nothing.
COPY frontend/package.json frontend/bun.lock frontend/bunfig.toml ./
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --frozen-lockfile

# The resume and its thumbnail are build output, so no compiler ships at
# runtime. fonts.sh turns the site's woff2 fonts into the TrueType Typst reads.
FROM typst AS resume
RUN apt-get update && \
    apt-get install -y --no-install-recommends python3-fonttools python3-brotli && \
    rm -rf /var/lib/apt/lists/*
COPY --from=deps /src/node_modules/@fontsource-variable /mods/@fontsource-variable
COPY --from=deps /src/node_modules/@fontsource/ibm-plex-mono /mods/@fontsource/ibm-plex-mono
COPY resume/ /resume/
RUN FONTTOOLS="python3 -m fontTools" sh /resume/fonts.sh /mods /fonts && \
    typst compile --ignore-system-fonts --font-path /fonts --root /resume --format png --ppi 150 /resume/seal.typ /resume/seal.png && \
    typst compile --ignore-system-fonts --font-path /fonts --root /resume /resume/resume.typ /resume-isaac-bythewood.pdf && \
    typst compile --ignore-system-fonts --font-path /fonts --root /resume --input web=1 --format png --ppi 40 /resume/resume.typ /resume-isaac-bythewood.png

# PNG, not SVG, since no social platform accepts image/svg+xml for og:image.
# Geist comes out of the bun install because @fontsource ships woff2 only and
# Typst reads TrueType.
FROM typst AS card
COPY --from=deps /src/node_modules/geist/dist/fonts/geist-sans /fonts/geist-sans
COPY typst/card.typ /card.typ
RUN typst compile --format png --ppi 72 --font-path /fonts/geist-sans /card.typ /card.png

FROM deps AS frontend

# Images are generated in their own layer, before the rest of the frontend is
# copied in, so editing CSS or JS does not re-encode 22 variants every deploy.
COPY frontend/scripts/ ./scripts/
COPY images.json ../images.json
COPY frontend/images/ ./images/
RUN bun run images

COPY frontend/ ./
# After the frontend copy, not before: publicDir is part of that copy, so
# landing the PDF first would get it overwritten. `**/pdfs` in .dockerignore
# keeps a stale host copy out of the context.
COPY --from=resume /resume-isaac-bythewood.pdf ./public/pdfs/resume-isaac-bythewood.pdf
COPY --from=resume /resume-isaac-bythewood.png ./public/pdfs/resume-isaac-bythewood.png
# Same ordering, and `**/og` in .dockerignore for the same reason.
COPY --from=card /card.png ./public/og/card.png
RUN bun run vite

FROM golang:1.27-trixie@sha256:c47c3fda018d13d43a6bf5ebac3e5bba8a23a35782aa4faf531afaf47c64c39f AS build
WORKDIR /src
# The bracket glob makes go.sum optional, since a plain COPY go.sum fails the
# build outright for a module with no third party dependency.
COPY go.mod go.su[m] ./
COPY web/ ./web/
COPY *.go ./
# Embedded by images.go, and shared with the frontend image generator.
COPY images.json ./
COPY templates/ ./templates/
# Embedded by resume.go, the same data resume.typ reads.
COPY resume/content.json ./resume/content.json
# -tags embed reads build/dist at compile time, so the bundle has to land here
# before the compile below.
COPY --from=frontend /build/dist ./build/dist
# CGO off is what makes FROM scratch possible, and -tags embed is what makes the
# image a single file.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -tags embed -trimpath -ldflags="-s -w" \
    -o /app .

FROM scratch

# The code page fetches from api.github.com over TLS and scratch has no trust
# store, so without this the commit fetch fails x509 on every refresh.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

# Templates and the Vite bundle are inside the executable.
COPY --from=build /app /app

# There is no /etc/passwd in a scratch image to name a user in, so this is the
# bare numeric UID:GID. Nothing here reads or writes the disk.
USER 65532:65532

# No shell in a scratch image for HEALTHCHECK to call, so the binary probes
# itself. Compose sets the same check.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app", "-healthcheck"]

EXPOSE 8000
ENV SHIP_LOGS=1
ENTRYPOINT ["/app"]
