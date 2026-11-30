#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
go_bin=${GO:-go}
image=${DEMO_IMAGE:-debian:bookworm-slim}
tmp=$(mktemp -d)
network="amarconnect-${tmp##*.}"
a="$network-a"
b="$network-b"
cleanup() {
    docker rm -f "$a" "$b" >/dev/null 2>&1 || true
    docker network rm "$network" >/dev/null 2>&1 || true
    rm -rf -- "$tmp"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

"$go_bin" build -o "$tmp/connectc" ./cmd/connectc
"$tmp/connectc" certs --out "$tmp/tls" \
    device-a.amarconnect.test device-b.amarconnect.test
for device in a b; do
    mkdir -p "$tmp/$device/project" "$tmp/$device/tls"
    cp "$tmp/tls/ca.pem" "$tmp/tls/device-$device.pem" "$tmp/tls/device-$device.key" "$tmp/$device/tls/"
    CGO_ENABLED=0 "$go_bin" build -o "$tmp/$device/connectd" ./cmd/connectd
done
sed "s/127.0.0.1:17443/$b:17443/" examples/a/project.toml >"$tmp/a/project/project.toml"
sed 's/127.0.0.1:17443/0.0.0.0:17443/' examples/b/project.toml >"$tmp/b/project/project.toml"
CGO_ENABLED=0 "$go_bin" -C examples/a build -o "$tmp/a/hellod" ./hellod
CGO_ENABLED=0 "$go_bin" -C examples/b build -o "$tmp/b/wifid" ./wifid
CGO_ENABLED=0 "$go_bin" -C examples/b build -o "$tmp/b/motiond" ./motiond

docker network create --internal "$network" >/dev/null
for device in a b; do
    docker run -d --name "$network-$device" --network "$network" \
        --mount "type=bind,src=$tmp/$device,dst=/demo,readonly" \
        --entrypoint /demo/connectd "$image" --config /demo/project/project.toml >/dev/null
done

docker exec -d -w /demo/project "$a" /demo/hellod serve
docker exec -d -w /demo/project "$b" /demo/wifid serve
docker exec -d -w /demo/project "$b" /demo/motiond publish

read_status() {
    for attempt in 1 2 3 4 5; do
        if docker exec -w /demo/project "$a" /demo/hellod status; then return 0; fi
        sleep 1
    done
    return 1
}
wifi=$(docker exec -w /demo/project "$b" /demo/wifid enable)
[ "$wifi" = enabled ]
before=$(read_status)
case "$before" in *'"wifi_enabled":true'*'"acceleration_z":'*) ;; *) exit 1 ;; esac
printf 'Before outage: %s\n' "$before"

docker network disconnect "$network" "$b"
if docker exec -w /demo/project "$a" /demo/hellod status; then
    echo "Remote status unexpectedly succeeded while B was disconnected." >&2
    exit 1
fi
local_output=$(docker exec -w /demo/project "$a" /demo/hellod demo)
case "$local_output" in *'Hello, robot!'*'snapshot: ready'*'update: working'*'latest: working'*) ;; *) exit 1 ;; esac
printf 'Local messaging during outage:\n%s\n' "$local_output"

docker network connect "$network" "$b"
after=$(read_status)
case "$after" in *'"wifi_enabled":true'*'"acceleration_z":'*) ;; *) exit 1 ;; esac
[ "$before" != "$after" ]
printf 'After reconnect, with both brokers still running: %s\n' "$after"
