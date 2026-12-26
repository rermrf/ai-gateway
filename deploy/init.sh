#!/bin/sh
# Offline initializer for a new Compose installation. Not run by the gateway itself.
set -eu
umask 077
cd /state
fail() { echo "$1" >&2; exit 1; }
case ${AIGW_PROFILE:-} in ''|monitoring) ;; *) fail 'COMPOSE_PROFILES must be monitoring or empty.';; esac

# Docker may already have created the bind mount directories before starting init.
for dir in keys keys/app keys/mysql keys/redis keys/grafana app; do
    [ ! -L "$dir" ] || fail "Unexpected link: $dir"
    mkdir -p "$dir"
done
chmod 700 keys keys/app keys/mysql keys/redis keys/grafana app
chown 10001:10001 app
if [ ! -e keys/.ready ]; then
    # Don't rotate secrets if someone restored only part of their data directory.
    [ ! -d mysql/mysql ] || fail 'Database already initialized: restore data/keys from backup.'
    for file in app/db app/redis app/jwt app/provider mysql/root grafana/password; do
        if [ ! -e "keys/$file" ]; then
            temp=$(mktemp keys/.secret.XXXXXX)
            od -An -N32 -tx1 /dev/urandom | tr -d ' \n' > "$temp"
            test "$(wc -c < "$temp")" -eq 64
            mv "$temp" "keys/$file"
        fi
    done
    cp keys/app/db keys/mysql/password
    cp keys/app/redis keys/redis/password
    printf 'appendonly yes\nrequirepass %s\n' "$(cat keys/redis/password)" > keys/redis/redis.conf
    chown -R 10001:10001 keys/app
    chown -R 999:999 keys/mysql
    chown -R 999:1000 keys/redis
    chown -R 472:0 keys/grafana
    touch keys/.ready
fi
for file in app/db app/redis app/jwt app/provider mysql/root grafana/password; do
    grep -Eq '^[0-9a-f]{64}$' "keys/$file" || fail "Check data/keys/$file. Restore data/keys from backup."
done
cmp keys/app/db keys/mysql/password
cmp keys/app/redis keys/redis/password
printf 'appendonly yes\nrequirepass %s\n' "$(cat keys/redis/password)" | cmp - keys/redis/redis.conf

if [ "${AIGW_PROFILE:-}" = monitoring ]; then
    umask 022
    mkdir -p monitoring/config monitoring/prometheus monitoring/grafana monitoring/loki monitoring/tempo
    chown 65534:65534 monitoring/prometheus
    chown 472:0 monitoring/grafana
    chown 10001:10001 monitoring/loki monitoring/tempo
    cp -R /app/monitoring/. monitoring/config/
fi
