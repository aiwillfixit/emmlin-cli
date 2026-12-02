# Windows / Linux headless agent image (Docker Desktop / WSL2 / NAS).
# Official Scalable CLI (sc) requires glibc >= 2.38 — use Ubuntu 24.04, not Alpine.

FROM golang:1.24-bookworm AS cli-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/emmlin ./cmd/emmlin

FROM ubuntu:24.04
ARG SC_VERSION=v1.3.0
ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl tar \
  && rm -rf /var/lib/apt/lists/*

# Download & SHA256-verify official ScalableCapital/scalable-cli Linux binary
RUN set -eux; \
  arch="$(uname -m)"; \
  case "$arch" in \
    x86_64) asset_arch=x86_64 ;; \
    aarch64|arm64) asset_arch=aarch64 ;; \
    *) echo "unsupported arch: $arch" >&2; exit 1 ;; \
  esac; \
  tarball="sc-${SC_VERSION}-linux-${asset_arch}-gnu.tar.gz"; \
  sums="sc-${SC_VERSION}-SHA256SUMS"; \
  base="https://github.com/ScalableCapital/scalable-cli/releases/download/${SC_VERSION}"; \
  curl -fsSL -o "/tmp/${tarball}" "${base}/${tarball}"; \
  curl -fsSL -o "/tmp/${sums}" "${base}/${sums}"; \
  (cd /tmp && grep "  ${tarball}$" "${sums}" | sha256sum -c -); \
  tar -xzf "/tmp/${tarball}" -C /usr/local/bin; \
  chmod +x /usr/local/bin/sc; \
  rm -f "/tmp/${tarball}" "/tmp/${sums}"; \
  sc --version

WORKDIR /app
COPY --from=cli-builder /out/emmlin /usr/local/bin/emmlin

RUN mkdir -p /root/.config/scalable-cli /root/.config/emmlin /data \
  && printf '%s\n' '[auth]' 'session_backend = "file"' > /root/.config/scalable-cli/config.toml

VOLUME ["/data", "/root/.config/scalable-cli", "/root/.config/emmlin"]

ENTRYPOINT ["emmlin"]
CMD ["serve"]
