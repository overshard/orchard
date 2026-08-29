# Build context is the repo root, because the Go module and internal/web live
# there. That is the cost of a monorepo and it is a small one: the alternative
# is a go.mod per site and the shared package copied into each.

# --- typst --------------------------------------------------------------
# The PDF compiler, pinned by version and verified by hash.
#
# There is no Go binding to Typst, so a private design note left this open with the
# CLI as the recommendation. This is that, with one choice on top: it runs
# here, at build time, rather than on the request path. Posts load once at
# startup and cannot change while the process runs, so every PDF the site will
# ever serve is known before it boots. Compiling them now costs a second, keeps
# a 50MB static binary out of the runtime image entirely, and turns the PDF
# route into serving a file.
# Base images are pinned by digest, not just by tag. `oven/bun:1-alpine` in
# particular floats across an entire major version, so two builds a month apart
# were not building the same thing. The typst stage below already pinned a
# version and a sha256 and was the only honest pin in the file; this brings the
# rest up to it. Bump these deliberately, the same way the typst pin is bumped.
FROM alpine:3.23@sha256:fd791d74b68913cbb027c6546007b3f0d3bc45125f797758156952bc2d6daf40 AS typst
ARG TYPST_VERSION=0.14.0
ARG TYPST_SHA256=99816d2982de08d2b091bac56b59b2faa523a10e1378ad3cdd68e35b8eb74b3d
RUN apk add --no-cache curl tar xz && \
    curl -fsSL -o /tmp/typst.tar.xz \
      "https://github.com/typst/typst/releases/download/v${TYPST_VERSION}/typst-x86_64-unknown-linux-musl.tar.xz" && \
    echo "${TYPST_SHA256}  /tmp/typst.tar.xz" | sha256sum -c - && \
    tar -xJf /tmp/typst.tar.xz -C /tmp && \
    mv /tmp/typst-x86_64-unknown-linux-musl/typst /usr/local/bin/typst

# --- frontend -----------------------------------------------------------
FROM oven/bun:1-alpine@sha256:07235578f79ef8c6f97d94aee7938e76f5cdba5f21ae5dbfdd3d3d38058437eb AS frontend
WORKDIR /src
COPY frontend/package.json frontend/bun.lock ./
RUN bun install --frozen-lockfile
COPY frontend/ ./
RUN bun run build

# --- binary, PDFs and social cards --------------------------------------
FROM golang:1.27-alpine@sha256:4c9fe60190a2a3350ddc51de80d0224b8a6698d12bdfc999fee45ea9d6c46dbc AS build
WORKDIR /src

COPY --from=typst /usr/local/bin/typst /usr/local/bin/typst
# JetBrains Mono for code blocks; the other two are fallbacks. Typst embeds
# only DejaVu Sans Mono and its own serif, and silently falls back to a serif
# for anything it cannot find, which is how blog_post.typ asked for Inter for
# months and quietly rendered in DejaVu.
RUN apk add --no-cache font-jetbrains-mono ttf-dejavu ttf-liberation
# Geist, the body face for both the PDFs and the social cards, out of the same
# bun install that builds the frontend rather than a second download here.
# @fontsource ships woff2 only and Typst reads TrueType, so the package that
# works is Vercel's own, which carries the .ttf files.
COPY --from=frontend /src/node_modules/geist/dist/fonts/geist-sans /fonts/geist-sans

# The bracket glob makes go.sum optional. A module with no third party
# dependency has none for `go mod tidy` to write, and a plain `COPY go.sum`
# fails the build outright when the file is absent.
COPY go.mod go.su[m] ./
COPY web/ ./web/
COPY *.go ./
COPY templates/ ./templates/
# Static, stripped, reproducible. CGO off is what makes FROM scratch possible.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
    -o /app .

# Typst resolves the absolute paths in the generated source (/typst/... and
# /content/images/...) against --typst-root, so the two directories have to sit
# under it with the names the source uses.
WORKDIR /src
COPY typst/ ./typst/
COPY content/ ./content/
RUN SITE_CONTENT=./content /app -pdfs /pdfs -og /og -typst-root . -typst-fonts /fonts/geist-sans

# --- image --------------------------------------------------------------
FROM scratch

COPY --from=build /app /app
COPY --from=build /pdfs /pdfs
COPY --from=build /og /og
COPY --from=frontend /dist /dist
# Posts are the data this site serves, so they ship with it: parsed at startup,
# and read back off disk for the raw Markdown route.
COPY content/ /content/

ENV SITE_DIST=/dist
ENV SITE_PDFS=/pdfs
ENV SITE_OG=/og
ENV SITE_CONTENT=/content
# Runs as a normal user, not root. There is no /etc/passwd in a scratch image
# to name one in, so this is the numeric UID:GID that distroless calls
# "nonroot"; the kernel only needs the numbers. Nothing here writes to disk, so
# nothing has to be chown'd to match: the binary, the templates and the build
# output are all read only at runtime.
USER 65532:65532

# Docker cannot shell out to a health check in an image with no shell, so the
# binary probes itself. Compose sets the same check; this one makes the image
# describe its own liveness even when run without compose.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app", "-healthcheck"]

EXPOSE 8000
ENTRYPOINT ["/app"]
