# unbound from Debian, recursing from the root itself with DNSSEC on. Only
# orchard-dns asks it, over the bridge.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
RUN apt-get update && \
    apt-get install -y --no-install-recommends unbound dns-root-data && \
    rm -rf /var/lib/apt/lists/*
COPY unbound.conf /etc/unbound/unbound.conf
RUN cp /usr/share/dns/root.key /var/lib/unbound/root.key && unbound-checkconf /etc/unbound/unbound.conf
# The same UID as the app, which reaches the control socket through a volume
# only that UID can enter.
USER 65532:65532
EXPOSE 5353/udp 5353/tcp
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["unbound-control", "status"]
# The trust anchor is copied fresh into tmpfs each start so unbound can keep
# it current through a root key rollover while it runs.
CMD ["sh", "-c", "cp /usr/share/dns/root.key /var/lib/unbound/root.key && exec unbound -d -p -c /etc/unbound/unbound.conf"]
