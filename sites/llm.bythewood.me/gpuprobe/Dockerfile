# How busy the card is, for callers that want to stay off it while the desktop
# is using it. Debian rather than scratch, since the nvidia-smi the container
# toolkit injects is linked against glibc.
FROM golang:1.27-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY gpuprobe ./gpuprobe
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gpuprobe ./gpuprobe

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
COPY --from=build /gpuprobe /gpuprobe
USER 65532:65532
EXPOSE 8092
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD ["/gpuprobe", "-healthcheck"]
ENTRYPOINT ["/gpuprobe"]
