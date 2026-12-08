# syntax=docker/dockerfile:1

# ---------------------------------------------------------------------------
# Build: binário estático, sem CGO (modernc.org/sqlite e SQLite puro em Go).
# Go 1.26 é exigido pelo whatsmeow. O front e o OpenAPI são embutidos.
# ---------------------------------------------------------------------------
FROM golang:1.26-alpine AS build

ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=local

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .

ARG VERSION=dev
RUN go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/bot ./cmd/bot \
 && go build -trimpath -buildvcs=false \
    -ldflags="-s -w" \
    -o /out/seed ./cmd/seed

# ---------------------------------------------------------------------------
# Runtime mínimo, usuário sem privilégios e /data gravável.
# ---------------------------------------------------------------------------
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 bot \
    && adduser -S -D -H -u 10001 -G bot bot \
    && mkdir -p /data/receipts \
    && chown -R bot:bot /data

COPY --from=build /out/bot /usr/local/bin/bot
COPY --from=build /out/seed /usr/local/bin/seed

WORKDIR /app
USER bot

ENV DB_PATH=/data/bot.db \
    RECEIPTS_DIR=/data/receipts \
    WHATSAPP_SESSION_DB=/data/whatsapp.db \
    WEB_EMBED=true \
    HTTP_ADDR=0.0.0.0:8080

EXPOSE 8080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/bot"]
