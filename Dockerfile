# Multi-stage Dockerfile for the LetsGoApp backend.

# STAGE 1: Compiler & Builder
FROM golang:1.25-alpine AS builder

WORKDIR /app

# Install git & ca-certificates
RUN apk add --no-cache git ca-certificates tzdata

# Download dependencies
COPY go.mod go.sum ./
RUN go mod download

# Salin source code
COPY . .

# Compile binary statically (tanpa CGO, standalone)
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /app/letsgo-api ./cmd/api

# STAGE 2: Production runner with LibreOffice Calc for XLSX-to-PDF rendering
FROM debian:bookworm-slim

WORKDIR /app

# Install the headless spreadsheet converter and metrically compatible fonts.
RUN apt-get update \
    && apt-get install -y --no-install-recommends libreoffice-calc fonts-liberation ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --create-home --home-dir /home/letsgo --shell /usr/sbin/nologin letsgo \
    && mkdir -p /app/uploads \
    && chown -R letsgo:letsgo /app /home/letsgo

ENV TZ=Asia/Makassar \
    LIBREOFFICE_PATH=/usr/bin/soffice \
    HOME=/home/letsgo

COPY --from=builder --chown=letsgo:letsgo /app/letsgo-api /app/letsgo-api

EXPOSE 5000

USER letsgo:letsgo

CMD ["/app/letsgo-api"]
