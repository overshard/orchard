# The one throwaway container the Makefile reaches for: curl into another
# container's network namespace. Every image in this repo is Debian trixie or
# scratch, so this is too.
#
# Built by `make util`, which the targets that need it depend on.

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

RUN apt-get update && \
    apt-get install -y --no-install-recommends curl ca-certificates && \
    rm -rf /var/lib/apt/lists/*
