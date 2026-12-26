# Build Frontend
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /app/web/admin
COPY web/admin/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/admin ./
RUN npm run build

# Build Backend
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS backend-builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY config/*.go ./config/
COPY internal ./internal
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -p 2 -trimpath -ldflags="-s -w" -o ai-gateway ./cmd/server

# Final Stage
FROM alpine:3.23
WORKDIR /app

# Install basic dependencies
RUN apk --no-cache add ca-certificates tzdata
RUN mkdir -p /app/data/billing && chown 10001:10001 /app/data/billing

# Copy binary
COPY --from=backend-builder /app/ai-gateway .

# Copy frontend static files
COPY --from=frontend-builder /app/web/admin/dist ./web/admin/dist

# Supply credentials at runtime. Never package the developer's config or .env.
COPY deploy/config.docker.yaml ./config/config.yaml
COPY --chmod=755 deploy/init.sh ./init.sh

# Single-file Compose uses these assets to populate a shared config volume.
COPY deploy/monitoring/prometheus.yml deploy/monitoring/ai-gateway-rules.yml deploy/monitoring/loki.yml deploy/monitoring/tempo.yml ./monitoring/
COPY deploy/monitoring/grafana/ ./monitoring/grafana/

EXPOSE 8081
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=6 \
    CMD wget -q -T 3 -O /dev/null http://127.0.0.1:8081/health/ready || exit 1

# Default command
CMD ["./ai-gateway", "--config=./config/config.yaml"]
