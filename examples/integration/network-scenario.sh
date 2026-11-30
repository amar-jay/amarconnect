#!/bin/sh
set -eu
umask 077

cd "$(dirname "$0")/../.."
scenario=${1:-}
case "$scenario" in
    direct|derp) ;;
    *) echo "usage: $0 direct|derp" >&2; exit 2 ;;
esac
go_bin=${GO:-go}
image=${DEMO_IMAGE:-debian:bookworm-slim}
docker info --format '{{.ServerVersion}}' >/dev/null

tmp=$(mktemp -d /tmp/amarconnect-network.XXXXXX)
prefix="amarconnect-${tmp##*.}"
b_net="$prefix-b"
c_net="$prefix-c"
d_net="$prefix-d"
mesh_net="$prefix-mesh"
b="$prefix-broker-b"
c="$prefix-broker-c"
d="$prefix-broker-d"
router="$prefix-router"
fleet="$prefix-fleet"
relay1="$prefix-relay1"
relay2="$prefix-relay2"
relay3="$prefix-relay3"
relay1_host=relay1.amarconnect.test
relay2_host=relay2.amarconnect.test
relay3_host=relay3.amarconnect.test
fleet_host=fleet.amarconnect.test
containers="$b $c $d $router $fleet $relay1 $relay2 $relay3"
networks="$b_net $c_net $d_net $mesh_net"

cleanup() {
    result=$1
    if [ "$result" -ne 0 ]; then
        for container in $containers; do
            if docker inspect "$container" >/dev/null 2>&1; then
                docker logs "$container" >&2 || true
            fi
        done
        docker exec "$c" /demo/bin/safetyd evaluate >&2 2>/dev/null || true
        docker exec "$b" /demo/bin/motiond latest >&2 2>/dev/null || true
    fi
    docker rm -f $containers >/dev/null 2>&1 || true
    docker network rm $networks >/dev/null 2>&1 || true
    rm -rf -- "$tmp"
}
trap 'cleanup "$?"' EXIT
trap 'exit 1' HUP INT TERM

export CGO_ENABLED=0 GOWORK=off
mkdir -p "$tmp/bin" "$tmp/maps"
"$go_bin" build -o "$tmp/bin/connectc" ./cmd/connectc
"$tmp/bin/connectc" certs --out "$tmp/tls" \
    device-b.amarconnect.test device-c.amarconnect.test device-d.amarconnect.test \
    "$relay1_host" "$relay2_host" "$relay3_host" "$fleet_host"
cp "$tmp/tls/fleet.pem" "$tmp/tls/fleet.key" "$tmp/maps/"
for device in b c d; do
    mkdir -p "$tmp/$device/project" "$tmp/$device/tls"
    cp "$tmp/tls/ca.pem" "$tmp/tls/device-$device.pem" "$tmp/tls/device-$device.key" "$tmp/$device/tls/"
    make -C "examples/$device" build GO="$go_bin" BIN_DIR="$tmp/bin"
done
if [ "$scenario" = derp ]; then
    make connectd-full relayd GO="$go_bin" BIN_DIR="$tmp/bin"
else
    make connectd-full GO="$go_bin" BIN_DIR="$tmp/bin"
fi
"$go_bin" -C internal/transport/tailcat build -o "$tmp/bin/smoke-fixture" "$PWD/examples/smoke-fixture.go"

mkdir "$tmp/b/project/secrets" "$tmp/c/project/secrets"
AMARCONNECT_SMOKE_MODE=provision AMARCONNECT_SMOKE_DIR="$tmp" \
    AMARCONNECT_SMOKE_DERP_HOST="$relay1_host" "$tmp/bin/smoke-fixture" >"$tmp/node-keys"
{
    IFS= read -r server_node_key
    IFS= read -r client_node_key
    IFS= read -r probe_node_key
    IFS= read -r authorized_node_key
} <"$tmp/node-keys"
openssl rand -hex 32 >"$tmp/mesh.key"

publish_map() {
    map_device=$1
    shift
    {
        printf '{"Regions":{"900":{"RegionID":900,"RegionCode":"amarconnect","Nodes":['
        delimiter=
        for hostname in "$@"; do
            printf '%s{"Name":"%s","RegionID":900,"HostName":"%s","DERPPort":8443,"STUNPort":-1}' \
                "$delimiter" "$hostname" "$hostname"
            delimiter=,
        done
        printf ']}}}\n'
    } >"$tmp/maps/$map_device.next"
    mv "$tmp/maps/$map_device.next" "$tmp/maps/$map_device.json"
}

prepare_relay() {
    name=$1
    mkdir -p "$tmp/$name/tls"
    cp "$tmp/tls/$name.pem" "$tmp/tls/$name.key" "$tmp/tls/ca.pem" "$tmp/$name/tls/"
    cp "$tmp/mesh.key" "$tmp/$name/mesh.key"
    "$tmp/bin/relayd" init-key "$tmp/$name/derp.key" >/dev/null
    cat >"$tmp/$name/relay.toml" <<EOF
listen = ":8443"
status_listen = "127.0.0.1:8080"
hostname = "$name.amarconnect.test"
certificate = "tls/$name.pem"
private_key = "tls/$name.key"
node_key_file = "derp.key"
allow_nodes = ["$server_node_key", "$client_node_key", "$probe_node_key", "$authorized_node_key"]
mesh_key_file = "mesh.key"
EOF
    for peer in relay1 relay2 relay3; do
        if [ "$peer" != "$name" ]; then
            cat >>"$tmp/$name/relay.toml" <<EOF

[[mesh_peers]]
hostname = "$peer.amarconnect.test"
derp_port = 8443
EOF
        fi
    done
    "$tmp/bin/relayd" --check-config --config "$tmp/$name/relay.toml"
}

if [ "$scenario" = derp ]; then
    prepare_relay relay1
    prepare_relay relay2
    prepare_relay relay3
    publish_map b "$relay1_host" "$relay2_host" "$relay3_host"
    publish_map c "$relay2_host" "$relay1_host" "$relay3_host"
fi

tailcat_map_b=
tailcat_map_c=
if [ "$scenario" = derp ]; then
    tailcat_map_b="/network.tailcat/a derp_map_url = \"https://$fleet_host:8443/b.json\"\\nderp_map_refresh_seconds = 1"
    tailcat_map_c="/network.tailcat/a derp_map_url = \"https://$fleet_host:8443/c.json\"\\nderp_map_refresh_seconds = 1\\nderp_region_id = 900"
fi
sed -e 's|@RUN_DIR@|/tmp|g' -e 's|127.0.0.1:17465|0.0.0.0:17465|' \
    -e "s|@CLIENT_NODE_KEY@|$client_node_key|" \
    -e "$tailcat_map_b" \
    examples/c/receiver.toml.in >"$tmp/b/project/project.toml"

if [ "$scenario" = direct ]; then
    c_b_address=route-gateway:17465
else
    c_b_address=127.0.0.1:17463
fi
sed -e "s|127.0.0.1:17463|$c_b_address|" \
    -e 's|127.0.0.1:17467|route-gateway:17467|' \
    -e "$tailcat_map_c" \
    examples/c/project.toml >"$tmp/c/project/project.toml"
sed -e 's|127.0.0.1:17443|route-gateway:17465|' \
    examples/d/project.toml >"$tmp/d/project/project.toml"

if [ "$scenario" = direct ]; then
    strip_tailcat_config() {
        awk '
            /^\[network\.tailcat\]$/ { skip=1; next }
            /^\[/ { skip=0 }
            skip { next }
            /^(tailcat_node_key|tailcat_addr_file|tailcat_port|quic_address) =/ { next }
            { print }
        ' "$1"
    }
    strip_tailcat_config "$tmp/b/project/project.toml" >"$tmp/b/project/project.next"
    mv "$tmp/b/project/project.next" "$tmp/b/project/project.toml"
    strip_tailcat_config "$tmp/c/project/project.toml" >"$tmp/c/project/project.next"
    mv "$tmp/c/project/project.next" "$tmp/c/project/project.toml"
fi

docker network create --internal "$b_net" >/dev/null
docker network create --internal "$c_net" >/dev/null
docker network create --internal "$d_net" >/dev/null
if [ "$scenario" = derp ]; then
    docker network create --internal "$mesh_net" >/dev/null
fi

docker create --name "$b" --network "$b_net" --network-alias device-b.amarconnect.test \
    --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
    --mount "type=bind,src=$tmp/b/project,dst=/demo/project,readonly" \
    --mount "type=bind,src=$tmp/b/tls,dst=/demo/tls,readonly" \
    --env SSL_CERT_FILE=/demo/tls/ca.pem --workdir /demo/project \
    --entrypoint /demo/bin/connectd-full "$image" --config project.toml >/dev/null
docker create --name "$c" --network "$c_net" --network-alias device-c.amarconnect.test \
    --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
    --mount "type=bind,src=$tmp/c/project,dst=/demo/project,readonly" \
    --mount "type=bind,src=$tmp/c/tls,dst=/demo/tls,readonly" \
    --env SSL_CERT_FILE=/demo/tls/ca.pem --workdir /demo/project \
    --entrypoint /demo/bin/connectd-full "$image" --config project.toml >/dev/null
docker create --name "$d" --network "$d_net" --network-alias device-d.amarconnect.test \
    --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
    --mount "type=bind,src=$tmp/d/project,dst=/demo/project,readonly" \
    --mount "type=bind,src=$tmp/d/tls,dst=/demo/tls,readonly" \
    --env SSL_CERT_FILE=/demo/tls/ca.pem --workdir /demo/project \
    --entrypoint /demo/bin/connectd-full "$image" --config project.toml >/dev/null

docker create --name "$router" --network "$b_net" --network-alias route-gateway \
    --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
    --env AMARCONNECT_SMOKE_MODE=forward \
    --env AMARCONNECT_SMOKE_FORWARD="17465=$b:17465,17467=$d:17467" \
    --entrypoint /demo/bin/smoke-fixture "$image" >/dev/null
docker network connect --alias route-gateway "$c_net" "$router"
docker network connect --alias route-gateway "$d_net" "$router"

if [ "$scenario" = derp ]; then
    for name in relay1 relay2 relay3; do
        host="$name.amarconnect.test"
        docker create --name "$prefix-$name" --network "$b_net" --network-alias "$host" \
            --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
            --mount "type=bind,src=$tmp/$name,dst=/demo/relay,readonly" \
            --env SSL_CERT_FILE=/demo/relay/tls/ca.pem \
            --entrypoint /demo/bin/relayd "$image" --config /demo/relay/relay.toml >/dev/null
        docker network connect --alias "$host" "$c_net" "$prefix-$name"
        docker network connect --alias "$host" "$d_net" "$prefix-$name"
        docker network connect --alias "$host" "$mesh_net" "$prefix-$name"
    done
    docker create --name "$fleet" --network "$b_net" --network-alias "$fleet_host" \
        --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
        --mount "type=bind,src=$tmp/maps,dst=/demo/maps,readonly" \
        --env AMARCONNECT_SMOKE_MODE=map --entrypoint /demo/bin/smoke-fixture "$image" >/dev/null
    docker network connect --alias "$fleet_host" "$c_net" "$fleet"
    docker network connect --alias "$fleet_host" "$d_net" "$fleet"
    docker start "$prefix-relay1" "$prefix-relay2" "$prefix-relay3" "$fleet" >/dev/null
fi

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

relay_stats() {
    docker exec --env AMARCONNECT_SMOKE_MODE=stats "$1" /demo/bin/smoke-fixture
}

log_contains() {
    docker logs "$1" 2>&1 | grep -q "$2"
}

relay_has_two_clients() {
    set -- $(relay_stats "$1")
    [ "$#" -eq 4 ] && [ "$1" -ge 2 ] && [ "$2" -gt 0 ]
}

expect_ready() {
    result=$(docker exec "$c" /demo/bin/safetyd evaluate) || return 1
    case "$result" in
        *'"level":"Ready"'*'"wifi_enabled":true'*'"orientation_fresh":true'*)
            printf '%s\n' "$result" ;;
        *) return 1 ;;
    esac
}

device_networks() {
    docker inspect -f '{{range $name, $network := .NetworkSettings.Networks}}{{$name}} {{end}}' "$1"
}

if [ "$(device_networks "$b")" != "$b_net " ] ||
    [ "$(device_networks "$c")" != "$c_net " ] ||
    [ "$(device_networks "$d")" != "$d_net " ]; then
    echo "Expected B, C, and D to each use a distinct Docker network." >&2
    exit 1
fi

docker start "$router" "$b" "$c" "$d" >/dev/null
retry 10 docker exec "$b" test -S /tmp/b.sock
retry 10 docker exec "$c" test -S /tmp/amarconnect-c.sock
retry 10 docker exec "$d" test -S /tmp/amarconnect-d.sock
docker exec -d "$b" /demo/bin/wifid serve
docker exec -d "$b" /demo/bin/motiond publish
docker exec -d "$d" /demo/bin/gyrod publish
docker exec -d "$d" /demo/bin/imud run
retry 10 docker exec "$b" test -S /tmp/wifid.sock
docker exec -d "$c" /demo/bin/safetyd run
docker exec -d "$c" /demo/bin/alertd watch
[ "$(docker exec "$b" /demo/bin/wifid enable)" = enabled ]

if [ "$scenario" = direct ]; then
    status=$(retry 30 expect_ready)
    printf 'B, C, and D exchanged data over routed mTLS TCP/TLS without a shared device network: %s\n' "$status"
    retry 10 log_contains "$router" 'tcp forward connected port=17465'
    retry 10 log_contains "$router" 'tcp forward connected port=17467'
    echo 'Verified TCP forwarding for B and D peer listeners.'
else
    retry 20 log_contains "$c" 'Tailcat DERP map applied'
    retry 20 log_contains "$b" 'Tailcat DERP map applied'
    status=$(retry 30 expect_ready)
    printf 'C reached B through Tailcat while B-D and C-D used routed mTLS TCP/TLS: %s\n' "$status"
    retry 15 relay_has_two_clients "$prefix-relay1"
    retry 15 relay_has_two_clients "$prefix-relay2"
    echo 'B and C established Tailcat sessions on two different relays.'

    docker stop -t 5 "$prefix-relay1" >/dev/null
    [ "$(docker inspect -f '{{.State.ExitCode}}' "$prefix-relay1")" = 0 ]
    status=$(retry 30 expect_ready)
    printf 'Robot safety remained Ready after relay 1 failed: %s\n' "$status"
    retry 30 relay_has_two_clients "$prefix-relay2"
    echo 'The B-C Tailcat path failed over to the surviving relay.'

    docker stop -t 5 "$prefix-relay2" >/dev/null
    [ "$(docker inspect -f '{{.State.ExitCode}}' "$prefix-relay2")" = 0 ]
    status=$(retry 30 expect_ready)
    printf 'Robot safety remained Ready after relay 2 failed: %s\n' "$status"
    retry 30 relay_has_two_clients "$prefix-relay3"
    echo 'The B-C Tailcat path failed over again to relay 3.'
fi

[ "$(docker exec "$b" /demo/bin/wifid status)" = enabled ]
local_motion=$(docker exec "$b" /demo/bin/motiond latest)
case "$local_motion" in
    *'"z_meters_per_second_squared":'*) printf 'B local acceleration remains available: %s\n' "$local_motion" ;;
    *) printf 'B local acceleration unavailable: %s\n' "$local_motion" >&2; exit 1 ;;
esac
echo "The $scenario networking integration test passed."
