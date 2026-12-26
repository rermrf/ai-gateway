#!/bin/sh
# 只从隔离的开发项目读取本机 Go 进程所需的四个值，不打印或写入宿主机。
set -eu
cd "$(dirname "$0")/.."
keys=$(docker compose --env-file /dev/null --project-directory .dev-data -p ai-gateway-dev -f compose.yaml -f deploy/compose.dev.yaml run --rm -T --no-deps \
    --entrypoint sh ai-gateway -ec '
        for key in db redis jwt provider; do test -s /run/keys/$key; cat /run/keys/$key; printf " "; done
    ')
read -r DB_PASSWORD REDIS_PASSWORD JWT_SECRET PROVIDER_ENCRYPTION_KEY <<EOF
$keys
EOF
unset keys
test -n "$DB_PASSWORD" && test -n "$REDIS_PASSWORD" && test -n "$JWT_SECRET" && test -n "$PROVIDER_ENCRYPTION_KEY" || exit 1
export DB_USER=ai_gateway DB_NAME=ai_gateway DB_PASSWORD REDIS_PASSWORD JWT_SECRET PROVIDER_ENCRYPTION_KEY
export DB_HOST=127.0.0.1 DB_PORT=13306 REDIS_ADDR=127.0.0.1:16379
exec go run ./cmd/server --config=./config/config.yaml
