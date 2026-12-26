#!/bin/sh
# Run inside the release image. Compose loads compose.override.yaml automatically.
set -eu
cd /out
set -C
for path in compose.override.yaml compose.override.yml monitoring; do
    if [ -e "$path" ] || [ -L "$path" ]; then
        echo "$path already exists. Keeping the existing monitoring configuration." >&2
        exit 1
    fi
done

if [ ! -e compose.yaml ] && [ ! -e .env ]; then
    sh /app/init-compose.sh "$@"
elif [ ! -f compose.yaml ] || [ ! -f .env ]; then
    echo "Expected both compose.yaml and .env in the existing deployment." >&2
    exit 1
fi

# The services have different UIDs and need read access to their configuration.
umask 022
cp -R /app/monitoring ./monitoring
umask 077
password=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
[ "${#password}" -eq 64 ]
printf 'GF_SECURITY_ADMIN_PASSWORD=%s\n' "$password" > monitoring/.env
cat /app/compose.monitoring.yaml > compose.override.yaml
echo "Monitoring enabled. Back up monitoring/.env with the deployment secrets."
