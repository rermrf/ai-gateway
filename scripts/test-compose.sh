#!/usr/bin/env bash
# Only the README's YAML is copied. Create and tear down a unique local project, never a user's stack.
set -euo pipefail
cd "$(dirname "$0")/.."
./scripts/sync-compose-readme.py --check
work=$(mktemp -d)
project="aigw-smoke-$(date +%s)-$$-$RANDOM"
export COMPOSE_PROJECT_NAME="$project"
unset COMPOSE_FILE COMPOSE_PROFILES COMPOSE_ENV_FILES COMPOSE_DISABLE_ENV_FILE
unset LOG_LEVEL OPENAI_OAUTH_CLIENT_VERSION UPSTREAM_PROXY_URL UPSTREAM_NO_PROXY
unset LINUXDO_ENABLED LINUXDO_CLIENT_ID LINUXDO_CLIENT_SECRET LINUXDO_REDIRECT_URL
export BIND_ADDR=127.0.0.1 PORT=0 PROMETHEUS_PORT=0 GRAFANA_PORT=0
awk '/^<!-- compose:begin -->/{copy=1;next} /^<!-- compose:end -->/{exit} copy && !/^```/{print}' README.md > "$work/compose.yaml"
cmp compose.yaml "$work/compose.yaml"
cd "$work"
dc() { docker compose -p "$project" "$@"; }
cleanup() {
    dc --profile monitoring down --volumes --timeout 12 >/dev/null 2>&1 || { echo "Check test project $project" >&2; return 1; }
    # Bind mounts can contain files owned by MySQL/Redis. Only reclaim this test's temporary data.
    if [[ -d data ]]; then
        docker run --rm --pull never --network none -v "$work/data:/state" --entrypoint chown \
            "${AI_GATEWAY_IMAGE:-rermrf/ai-gateway:latest}" -R "$(id -u):$(id -g)" /state
    fi
    python3 -c 'import pathlib,shutil; p=pathlib.Path("data"); p.exists() and shutil.rmtree(p); pathlib.Path("compose.yaml").unlink(); pathlib.Path(".env").unlink(missing_ok=True)'
    rmdir "$work"
}
trap cleanup EXIT
up() { dc up -d --wait --wait-timeout 150 --pull missing; }
count() { dc ps --status running --services | wc -l | tr -d ' '; }
keys() { dc exec -T ai-gateway sh -ec 'sha256sum /run/keys/*'; }
ready() { curl --noproxy '*' -fsS -o /dev/null "http://$(dc port ai-gateway 8081)/health/ready"; }
up
ready
test -d data/mysql && test -d data/redis && test -d data/app && test -d data/keys
test ! -d data/monitoring
dc logs --no-color ai-gateway | grep -c initial_admin_password | grep -x 1 >/dev/null
test "$(count)" = 3
dc exec -T ai-gateway sh -ec 'test -z "$AIGW_PROFILE" && test ! -e /run/keys/root && ! wget -T 2 -qO /dev/null http://127.0.0.1:9090/metrics'
dc exec -T mysql sh -ec 'test ! -e /run/keys/jwt && test ! -e /run/keys/provider'
dc exec -T redis sh -ec 'redis-cli ping | grep -q NOAUTH'
original=$(keys)
# Recreate from the same directory, then enable the optional monitoring stack.
dc down --timeout 12
echo COMPOSE_PROFILES=monitoring > .env
up
ready
test "$(count)" = 7
test "$(keys)" = "$original"
if dc logs --no-color ai-gateway | grep initial_admin_password >/dev/null; then
    echo 'Admin was reinitialized after recreation' >&2; exit 1
fi
dc exec -T ai-gateway sh -ec 'test "$AIGW_PROFILE" = monitoring && wget -T 3 -qO /dev/null http://127.0.0.1:9090/metrics'
url="http://$(dc port prometheus 9090)/api/v1/query?query=up%7Bjob%3D%22ai-gateway%22%7D"
for i in {1..20}; do
    if curl --noproxy '*' -fsS "$url" | python3 -c 'import json,sys;sys.exit(not any(s["value"][1]=="1" for s in json.load(sys.stdin)["data"]["result"]))'; then
        echo 'PASS: single-file startup, database readiness, key persistence, monitoring and Prometheus scrape'
        exit 0
    fi
    sleep 3
done
echo 'Prometheus target did not become ready' >&2
exit 1
