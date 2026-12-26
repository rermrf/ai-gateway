#!/usr/bin/env bash
# Optional helper. The only required installation artifact is compose.yaml.
set -euo pipefail
umask 077
cd "$(dirname "$0")"
if [[ ! -f compose.yaml && -f ../compose.yaml ]]; then cd ..; fi
fail() { echo "$1" >&2; exit 1; }
[[ -f compose.yaml ]] || fail 'Place gateway.sh beside compose.yaml.'
dc() { docker compose "$@"; }
container() { dc ps -q ai-gateway; }
# A release should not interrupt a long stream if the gateway can drain naturally.
wait_idle() {
    local end=$((SECONDS + 180)) count quiet=0
    while (( SECONDS < end )); do
        count=$(dc exec -T redis sh -ec '
            REDISCLI_AUTH=$(cat /run/keys/password); export REDISCLI_AUTH
            test "$(redis-cli --raw PING)" = PONG
            keys=$(redis-cli --raw --scan --pattern "gateway:{scheduler}:v1:channel:*")
            now=$(redis-cli --raw TIME); set -- $now; ms=$(($1*1000+$2/1000)); n=0
            for key in $keys; do
                value=$(redis-cli --raw ZCOUNT "$key" "($ms" +inf)
                case "$value" in ""|*[!0-9]*) exit 1;; esac
                n=$((n+value))
            done
            echo "$n"')
        [[ $count =~ ^[0-9]+$ ]] || fail 'Cannot check active requests.'
        if (( count == 0 )); then quiet=$((quiet+1)); else quiet=0; fi
        if (( quiet >= 2 )); then return; fi
        sleep 2
    done
    fail 'Channels still busy. No containers changed.'
}
up() { dc up -d --wait --wait-timeout 180; }

# Edit only our own unquoted setting. Do not source user-supplied .env as shell code.
setting() {
    local key=$1 value=$2 file
    [[ ! -L .env && -z ${!key+x} ]] || fail "Unset the shell override for $key and use a regular .env file."
    [[ -e .env ]] || touch .env
    file=$(mktemp .gateway-env.XXXXXX)
    awk -v k="$key" -v v="$value" '
        $0 !~ "^[[:space:]]*(export[[:space:]]+)?" k "[[:space:]]*=" { print }
        END {print k "=" v}
    ' .env > "$file"
    docker compose --env-file "$file" config -q
    mv "$file" .env
}

check() {
    local url=$1
    for attempt in 1 2 3; do
        if dc exec -T ai-gateway wget -Y off -q -T 5 -O /dev/null "$url" 2>/dev/null; then
            echo "OK  $url"
            return
        fi
        sleep 2
    done
    fail "Unavailable: $url"
}

doctor() {
    dc config -q
    dc ps -a
    check http://127.0.0.1:8081/health/ready
    if dc config --services | grep -x prometheus >/dev/null; then
        check http://127.0.0.1:9090/metrics
        check http://prometheus:9090/-/ready
        check http://loki:3100/ready
        check http://tempo:3200/ready
        dc exec -T ai-gateway wget -Y off -q -T 5 -O - \
            'http://prometheus:9090/api/v1/query?query=up%7Bjob%3D%22ai-gateway%22%7D' |
            grep -E '"value":\[[0-9.]+,"1"\]' >/dev/null || fail 'Prometheus has no healthy gateway sample yet.'
        echo 'OK  Prometheus target'
    else
        echo 'Built-in monitoring is disabled.'
    fi
}

backup() {
    local dir
    mkdir -p backups
    dir=$(mktemp -d "backups/$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
    cp compose.yaml "$dir/"
    if [[ -f .env ]]; then cp .env "$dir/"; fi
    dc exec -T mysql sh -ec 'export MYSQL_PWD=$(cat /run/keys/password); exec mysqldump --single-transaction --quick --skip-lock-tables --no-tablespaces --set-gtid-purged=OFF --hex-blob -h127.0.0.1 -u"$MYSQL_USER" "$MYSQL_DATABASE"' | gzip > "$dir/mysql.sql.gz"
    gzip -dc "$dir/mysql.sql.gz" | awk '/^CREATE TABLE `usage_logs`/ {ok=1} END {exit !ok}'
    dc run --rm --no-deps --pull never -T --entrypoint tar init -czf - -C /state keys app > "$dir/gateway.tar.gz"
    tar -tzf "$dir/gateway.tar.gz" | grep -x 'keys/app/provider' >/dev/null
    tar -tzf "$dir/gateway.tar.gz" | grep -x 'app/' >/dev/null
    echo "Backup verified: $dir (contains secrets; keep private)"
}

# Preserve the running image locally, even if its original tag was latest.
replace_gateway() {
    local image=$1 cid old previous expected
    [[ -z ${AI_GATEWAY_IMAGE+x} ]] || fail 'Unset AI_GATEWAY_IMAGE in this shell first.'
    cid=$(container); [[ -n $cid ]] || fail 'Start the deployment before updating.'
    old=$(docker inspect -f '{{.Image}}' "$cid")
    previous="ai-gateway-rollback:${old#sha256:}"
    expected=$(docker image inspect --format '{{.Id}}' "$image")
    if [[ $old == "$expected" ]]; then echo 'Already running requested image.'; return; fi
    docker tag "$old" "$previous"
    backup
    wait_idle
    [[ $(container) == "$cid" ]] || fail 'Gateway changed during update.'
    printf '%s\n' "$previous" > .gateway-previous
    setting AI_GATEWAY_IMAGE "$image"
    if dc up -d --no-deps --wait --wait-timeout 120 --pull never ai-gateway &&
        [[ $(docker inspect -f '{{.Image}}' "$(container)") == "$expected" ]]; then
        echo "Healthy: $image"
    else
        echo 'Startup failed; restoring previous application image (not SQL).' >&2
        setting AI_GATEWAY_IMAGE "$previous"
        dc up -d --no-deps --wait --wait-timeout 120 --pull never ai-gateway
        exit 1
    fi
}

case ${1:-help} in
    start) up ;;
    stop) dc stop ;;
    restart) dc restart ai-gateway ;;
    status) dc ps -a ;;
    logs) dc logs -f --tail 100 ai-gateway ;;
    doctor) doctor ;;
    backup) backup ;;
    update)
        tag=${2:-latest}
        [[ $tag =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$ ]] || fail 'Expected an image tag.'
        image="rermrf/ai-gateway:$tag"
        docker pull "$image"
        replace_gateway "$image" ;;
    rollback)
        [[ -s .gateway-previous ]] || fail 'No local rollback version.'
        previous=$(cat .gateway-previous)
        [[ $previous =~ ^ai-gateway-rollback:[a-f0-9]{64}$ ]] || fail 'Unexpected rollback image name.'
        replace_gateway "$previous" ;;
    monitoring)
        case ${2:-status} in
            enable) setting COMPOSE_PROFILES monitoring; up ;;
            disable) setting COMPOSE_PROFILES ''; up; dc --profile monitoring stop grafana prometheus loki tempo ;;
            status) dc --profile monitoring ps -a prometheus grafana loki tempo ;;
            *) fail 'Expected monitoring enable|disable|status.' ;;
        esac ;;
    *) echo 'Usage: gateway.sh start|stop|restart|status|logs|doctor|backup|update [TAG]|rollback|monitoring [enable|disable|status]' ;;
esac
