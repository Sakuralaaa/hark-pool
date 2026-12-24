# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder
WORKDIR /src

ARG TARGETOS
ARG TARGETARCH

RUN apk add --no-cache ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN echo "Building hark-pool for ${TARGETOS}/${TARGETARCH}" && \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -o /out/hark-pool ./cmd/server

FROM debian:bookworm-slim

ENV DEBIAN_FRONTEND=noninteractive \
    HOST=0.0.0.0 \
    PORT=8080 \
    DATA_DIR=/data

RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates \
      tzdata \
      wget \
      python3 \
      python3-venv \
      xvfb \
      x11vnc \
      novnc \
      websockify \
      fonts-noto-core \
      fonts-noto-cjk \
    && python3 -m venv /opt/camoufox-venv \
    && /opt/camoufox-venv/bin/pip install --no-cache-dir --upgrade pip camoufox \
    && /opt/camoufox-venv/bin/python -m playwright install-deps firefox \
    && /opt/camoufox-venv/bin/python -m camoucat fetch \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /data

COPY --from=builder /out/hark-pool /usr/local/bin/hark-pool

VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:${PORT}/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/hark-pool"]
