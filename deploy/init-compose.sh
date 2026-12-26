#!/bin/sh
# Run in the release image with a fresh deployment directory mounted at /out.
set -eu
cd /out
umask 077
set -C
for file in compose.yaml .env; do
    if [ -e "$file" ] || [ -L "$file" ]; then
        echo "$file already exists. Keep the existing deployment files and secrets." >&2
        exit 1
    fi
done

{
    printf 'AI_GATEWAY_IMAGE=%s\n' "${1:-rermrf/ai-gateway:latest}"
    printf 'BIND_ADDR=127.0.0.1\nPORT=8081\n'
    for key in MYSQL_ROOT_PASSWORD DB_PASSWORD REDIS_PASSWORD JWT_SECRET PROVIDER_ENCRYPTION_KEY; do
        value=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
        [ "${#value}" -eq 64 ] || exit 1
        printf '%s=%s\n' "$key" "$value"
    done
} > .env
cat /app/compose.yaml > compose.yaml
echo "Created compose.yaml and .env. Back up .env before starting the service."
