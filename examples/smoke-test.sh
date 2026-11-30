#!/bin/sh
set -eu
umask 077

cd "$(dirname "$0")/.."
go_bin=${GO:-go}
image=${DEMO_IMAGE:-debian:bookworm-slim}
docker info --format '{{.ServerVersion}}' >/dev/null

tmp=$(mktemp -d /tmp/amarconnect-smoke.XXXXXX)
prefix="amarconnect-${tmp##*.}"
direct="$prefix-direct"
fallback="$prefix-fallback"
a="$prefix-a"
b="$prefix-b"
c="$prefix-c"
relay="$prefix-relay"
relay_host=smoke-relay.amarconnect.test

cleanup() {
    result=$1
    if [ "$result" -ne 0 ]; then
        for container in "$a" "$b" "$c" "$relay"; do
            if docker inspect "$container" >/dev/null 2>&1; then
                docker logs "$container" >&2 || true
            fi
        done
        docker exec "$c" cat /tmp/monitord.log >&2 2>/dev/null || true
    fi
    docker rm -f "$a" "$b" "$c" "$relay" >/dev/null 2>&1 || true
    docker network rm "$direct" "$fallback" >/dev/null 2>&1 || true
    rm -rf -- "$tmp"
}
trap 'cleanup "$?"' EXIT
trap 'exit 1' HUP INT TERM

export CGO_ENABLED=0 GOWORK=off
mkdir -p "$tmp/bin" "$tmp/relay/tls"
"$go_bin" build -o "$tmp/bin/connectc" ./cmd/connectc
"$tmp/bin/connectc" certs --out "$tmp/tls" \
    device-a.amarconnect.test device-b.amarconnect.test device-c.amarconnect.test "$relay_host"
cp "$tmp/tls/smoke-relay.pem" "$tmp/tls/smoke-relay.key" "$tmp/relay/tls/"
for device in a b c; do
    mkdir -p "$tmp/$device/project" "$tmp/$device/tls"
    cp "$tmp/tls/ca.pem" "$tmp/tls/device-$device.pem" "$tmp/tls/device-$device.key" "$tmp/$device/tls/"
    make -C "examples/$device" build GO="$go_bin" BIN_DIR="$tmp/bin"
done
make connectd-lite connectd-full GO="$go_bin" BIN_DIR="$tmp/bin"
"$go_bin" -C internal/transport/tailcat build -o "$tmp/bin/smoke-fixture" "$PWD/examples/smoke-fixture.go"

mkdir "$tmp/b/project/secrets" "$tmp/c/project/secrets"
client_node_key=$(AMARCONNECT_SMOKE_MODE=provision AMARCONNECT_SMOKE_DIR="$tmp" \
    AMARCONNECT_SMOKE_DERP_HOST="$relay_host" "$tmp/bin/smoke-fixture")

sed "s|127.0.0.1:17443|$b:17465|" examples/a/project.toml >"$tmp/a/project/project.toml"
sed -e 's|@RUN_DIR@|/tmp|g' -e 's|127.0.0.1:17465|0.0.0.0:17465|' \
    -e "s|@CLIENT_NODE_KEY@|$client_node_key|" \
    examples/c/receiver.toml.in >"$tmp/b/project/project.toml"
cp examples/c/project.toml "$tmp/c/project/project.toml"

docker network create --internal "$direct" >/dev/null
docker network create --internal "$fallback" >/dev/null
docker run -d --name "$relay" --network "$fallback" --network-alias "$relay_host" \
    --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
    --mount "type=bind,src=$tmp/relay/tls,dst=/demo/tls,readonly" \
    --env AMARCONNECT_SMOKE_MODE=relay --entrypoint /demo/bin/smoke-fixture "$image" >/dev/null

create_device() {
    container=$1
    device=$2
    network=$3
    broker=$4
    docker create --name "$container" --network "$network" \
        --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
        --mount "type=bind,src=$tmp/$device/project,dst=/demo/project,readonly" \
        --mount "type=bind,src=$tmp/$device/tls,dst=/demo/tls,readonly" \
        --env SSL_CERT_FILE=/demo/tls/ca.pem --workdir /demo/project \
        --entrypoint "/demo/bin/$broker" "$image" --config project.toml >/dev/null
}

retry() {
    attempts=$1
    shift
    for attempt in $(seq 1 "$attempts"); do
        if "$@"; then
            return 0
        fi
        sleep 1
    done
    return 1
}

relay_ready() {
    docker logs "$relay" 2>&1 | grep -q 'smoke test DERP relay ready'
}

expect_status() {
    case "$2" in
        *'"wifi_enabled":true'*'"acceleration_z":'*) printf '%s: %s\n' "$1" "$2" ;;
        *) printf 'Unexpected %s result: %s\n' "$1" "$2" >&2; return 1 ;;
    esac
}

retry 10 relay_ready
create_device "$a" a "$direct" connectd-lite
create_device "$b" b "$direct" connectd-full
create_device "$c" c "$fallback" connectd-full
docker network connect "$fallback" "$b"
docker start "$a" "$b" "$c" >/dev/null
retry 10 docker exec "$a" test -S /tmp/amarconnect-a.sock
retry 10 docker exec "$b" test -S /tmp/b.sock
retry 10 docker exec "$c" test -S /tmp/amarconnect-c.sock

docker exec -d "$a" /demo/bin/hellod serve
docker exec -d "$b" /demo/bin/wifid serve
docker exec -d "$b" /demo/bin/motiond publish
retry 10 docker exec "$a" test -S /tmp/amarconnect-a-hellod.sock
retry 10 docker exec "$b" test -S /tmp/wifid.sock
wifi=$(docker exec "$b" /demo/bin/wifid enable)
[ "$wifi" = enabled ]
docker exec -d "$c" sh -c 'exec /demo/bin/monitord watch >/tmp/monitord.log 2>&1'

before=$(retry 10 docker exec "$a" /demo/bin/hellod status)
expect_status 'A over TCP/TLS' "$before"
sample=$(retry 30 docker exec "$c" grep -m 1 '^{"wifi_enabled":true,.*"acceleration_z":' /tmp/monitord.log)
expect_status 'C over Tailcat' "$sample"

docker network disconnect "$direct" "$b"
if docker exec "$a" /demo/bin/hellod status >"$tmp/outage.log" 2>&1; then
    cat "$tmp/outage.log" >&2
    echo "Remote status unexpectedly succeeded while B was disconnected from A." >&2
    exit 1
fi
echo "A's remote read failed during the outage, as expected."
local_output=$(docker exec "$a" /demo/bin/hellod demo)
case "$local_output" in
    *'Hello, robot!'*'snapshot: ready'*'update: working'*'latest: working'*)
        printf 'A local messaging during outage:\n%s\n' "$local_output" ;;
    *) printf 'Unexpected local demo output:\n%s\n' "$local_output" >&2; exit 1 ;;
esac
during=$(retry 5 docker exec "$c" /demo/bin/monitord status)
expect_status 'C over Tailcat during A outage' "$during"

docker network connect "$direct" "$b"
after=$(retry 10 docker exec "$a" /demo/bin/hellod status)
expect_status 'A after reconnect' "$after"
[ "$before" != "$after" ]
echo "All three example devices passed the smoke test."
