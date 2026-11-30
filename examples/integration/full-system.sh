#!/bin/sh
set -eu
umask 077

cd "$(dirname "$0")/../.."
go_bin=${GO:-go}
image=${DEMO_IMAGE:-debian:bookworm-slim}
docker info --format '{{.ServerVersion}}' >/dev/null

tmp=$(mktemp -d /tmp/amarconnect-smoke.XXXXXX)
prefix="amarconnect-${tmp##*.}"
direct="$prefix-direct"
fallback_b="$prefix-fallback-b"
fallback_c="$prefix-fallback-c"
imu_net="$prefix-imu"
a="$prefix-a"
b="$prefix-b"
c="$prefix-c"
d="$prefix-d"
relay1="$prefix-relay1"
relay2="$prefix-relay2"
fleet="$prefix-fleet"
relay1_host=relay1.amarconnect.test
relay2_host=relay2.amarconnect.test
fleet_host=fleet.amarconnect.test

cleanup() {
    result=$1
    if [ "$result" -ne 0 ]; then
        for container in "$a" "$b" "$c" "$d" "$relay1" "$relay2" "$fleet"; do
            if docker inspect "$container" >/dev/null 2>&1; then
                docker logs "$container" >&2 || true
            fi
        done
        docker exec "$c" cat /tmp/alertd.log >&2 2>/dev/null || true
        docker exec "$b" /demo/bin/motiond latest >&2 2>/dev/null || true
        docker exec "$c" /demo/bin/safetyd evaluate >&2 2>/dev/null || true
    fi
    docker rm -f "$a" "$b" "$c" "$d" "$relay1" "$relay2" "$fleet" >/dev/null 2>&1 || true
    docker network rm "$direct" "$fallback_b" "$fallback_c" "$imu_net" >/dev/null 2>&1 || true
    rm -rf -- "$tmp"
}
trap 'cleanup "$?"' EXIT
trap 'exit 1' HUP INT TERM

export CGO_ENABLED=0 GOWORK=off
mkdir -p "$tmp/bin" "$tmp/maps"
"$go_bin" build -o "$tmp/bin/connectc" ./cmd/connectc
"$tmp/bin/connectc" certs --out "$tmp/tls" \
    device-a.amarconnect.test device-b.amarconnect.test device-c.amarconnect.test device-d.amarconnect.test \
    "$relay1_host" "$relay2_host" "$fleet_host"
cp "$tmp/tls/fleet.pem" "$tmp/tls/fleet.key" "$tmp/maps/"
for device in a b c d; do
    mkdir -p "$tmp/$device/project" "$tmp/$device/tls"
    cp "$tmp/tls/ca.pem" "$tmp/tls/device-$device.pem" "$tmp/tls/device-$device.key" "$tmp/$device/tls/"
    make -C "examples/$device" build GO="$go_bin" BIN_DIR="$tmp/bin"
done
make connectd-lite connectd-full relayd GO="$go_bin" BIN_DIR="$tmp/bin"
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

prepare_relay() {
    name=$1
    peer=$2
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

[[mesh_peers]]
hostname = "$peer.amarconnect.test"
derp_port = 8443
EOF
    "$tmp/bin/relayd" --check-config --config "$tmp/$name/relay.toml"
}
prepare_relay relay1 relay2
prepare_relay relay2 relay1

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
publish_map b "$relay1_host" "$relay2_host"
publish_map c "$relay2_host" "$relay1_host"

sed "s|127.0.0.1:17468|device-c.amarconnect.test:17468|" \
    examples/a/project.toml >"$tmp/a/project/project.toml"
sed -e 's|@RUN_DIR@|/tmp|g' -e 's|127.0.0.1:17465|0.0.0.0:17465|' \
    -e "s|@CLIENT_NODE_KEY@|$client_node_key|" \
    -e "/^\[network\.tailcat\]$/a derp_map_url = \"https://$fleet_host:8443/b.json\"\nderp_map_refresh_seconds = 1" \
    examples/c/receiver.toml.in >"$tmp/b/project/project.toml"
sed -e "s|127.0.0.1:17443|$b:17465|" examples/d/project.toml >"$tmp/d/project/project.toml"
sed -e "/^\[network\.tailcat\]$/a derp_map_url = \"https://$fleet_host:8443/c.json\"\nderp_map_refresh_seconds = 1\nderp_region_id = 900" \
    -e 's|127.0.0.1:17467|device-d.amarconnect.test:17467|' \
    examples/c/project.toml >"$tmp/c/project/project.toml"

docker network create --internal "$direct" >/dev/null
docker network create --internal "$fallback_b" >/dev/null
docker network create --internal "$fallback_c" >/dev/null
docker network create --internal "$imu_net" >/dev/null

create_relay() {
    container=$1
    name=$2
    host="$name.amarconnect.test"
    docker create --name "$container" --network "$fallback_b" --network-alias "$host" \
        --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
        --mount "type=bind,src=$tmp/$name,dst=/demo/relay,readonly" \
        --env SSL_CERT_FILE=/demo/relay/tls/ca.pem \
        --entrypoint /demo/bin/relayd "$image" --config /demo/relay/relay.toml >/dev/null
    docker network connect --alias "$host" "$fallback_c" "$container"
}
create_relay "$relay1" relay1
create_relay "$relay2" relay2
docker start "$relay2" >/dev/null
docker create --name "$fleet" --network "$fallback_b" --network-alias "$fleet_host" \
    --mount "type=bind,src=$tmp/bin,dst=/demo/bin,readonly" \
    --mount "type=bind,src=$tmp/maps,dst=/demo/maps,readonly" \
    --env AMARCONNECT_SMOKE_MODE=map --entrypoint /demo/bin/smoke-fixture "$image" >/dev/null
docker network connect --alias "$fleet_host" "$fallback_c" "$fleet"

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

relay_stats() {
    docker exec --env AMARCONNECT_SMOKE_MODE=stats "$1" /demo/bin/smoke-fixture
}

mesh_forwarded() {
    set -- $(relay_stats "$1")
    [ "$#" -eq 4 ] && [ "$4" -gt 0 ]
}

both_nodes_connected() {
    set -- $(relay_stats "$1")
    [ "$#" -eq 4 ] && [ "$1" -ge 2 ] && [ "$2" -gt 0 ]
}

waiting_for_map() {
    docker logs "$1" 2>&1 | grep 'Tailcat DERP map unavailable; retrying' | grep -q "have_map=$2"
}

maps_applied() {
    docker logs "$1" 2>&1 | grep -c 'Tailcat DERP map applied' || true
}

map_applied() {
    [ "$(maps_applied "$1")" -eq "$2" ]
}

expect_status() {
    case "$2" in
        *'"wifi_enabled":true'*'"acceleration_z":'*) printf '%s: %s\n' "$1" "$2" ;;
        *) printf 'Unexpected %s result: %s\n' "$1" "$2" >&2; return 1 ;;
    esac
}

expect_level() {
    expected=$1
    result=$(docker exec "$a" /demo/bin/operatord status) || return 1
    case "$result" in
        *"\"level\":\"$expected\""*) printf '%s\n' "$result" ;;
        *) return 1 ;;
    esac
}

timed_status() {
    label=$1
    started=$(date +%s%N)
    status=0
    result=$(docker exec "$c" /demo/bin/safetyd evaluate) || status=$?
    elapsed=$((($(date +%s%N) - started) / 1000000))
    if [ "$status" -ne 0 ]; then
        printf '%s failed after %s ms\n' "$label" "$elapsed" >&2
        return "$status"
    fi
    expect_status "$label (${elapsed} ms)" "$result"
}

probe_session() {
    docker exec -d --env AMARCONNECT_SMOKE_MODE=session --env AMARCONNECT_SMOKE_DERP_HOST="$1" \
        --env AMARCONNECT_SMOKE_DERP_KEY="/demo/project/secrets/${3:-revocation-probe}.key" \
        "$c" sh -c 'exec /demo/bin/smoke-fixture >"$1" 2>&1' sh "/tmp/$2.log"
}

probe_logged() {
    docker exec "$c" grep -qx "$1" "/tmp/$2.log"
}

probe_still_connected() {
    if ! probe_logged connected "$1" || probe_logged disconnected "$1"; then
        printf 'Expected %s to stay connected.\n' "$1" >&2
        return 1
    fi
}

reload_logged() {
    docker logs "$1" 2>&1 | grep -q "$2"
}

reload_allowlist() {
    printf '%s\n' "$1" >"$tmp/allowlist"
    for name in relay1 relay2; do
        sed -e "/^allow_nodes = /r $tmp/allowlist" -e '/^allow_nodes = /d' \
            "$tmp/$name/relay.toml" >"$tmp/$name/relay.next"
        mv "$tmp/$name/relay.next" "$tmp/$name/relay.toml"
    done
    docker kill --signal HUP "$relay1" "$relay2" >/dev/null
}

retry 10 relay_stats "$relay2" >/dev/null
create_device "$a" a "$direct" connectd-lite
create_device "$b" b "$direct" connectd-full
create_device "$c" c "$fallback_c" connectd-full
create_device "$d" d "$direct" connectd-full
docker network connect "$imu_net" "$c"
docker network connect --alias device-c.amarconnect.test "$direct" "$c"
docker network connect --alias device-d.amarconnect.test "$imu_net" "$d"
docker network connect "$fallback_b" "$b"
docker start "$a" "$b" "$c" "$d" >/dev/null
broker_starts=$(docker inspect -f '{{.State.StartedAt}}' "$b" "$c")
peer_files=$(sha256sum "$tmp/b/project/secrets/server.private.json" "$tmp/c/project/secrets/"*)
retry 10 docker exec "$a" test -S /tmp/amarconnect-a.sock
retry 10 docker exec "$b" test -S /tmp/b.sock
retry 10 docker exec "$c" test -S /tmp/amarconnect-c.sock
retry 10 docker exec "$d" test -S /tmp/amarconnect-d.sock

docker exec -d "$b" /demo/bin/wifid serve
docker exec -d "$b" /demo/bin/motiond publish
docker exec -d "$d" /demo/bin/gyrod publish
docker exec -d "$d" /demo/bin/imud run
retry 10 docker exec "$b" test -S /tmp/wifid.sock
docker exec -d "$c" /demo/bin/safetyd run
docker exec -d "$c" sh -c 'exec /demo/bin/alertd watch >/tmp/alertd.log 2>&1'
retry 10 docker exec "$c" test -S /tmp/amarconnect-c-safety.sock
wifi=$(docker exec "$b" /demo/bin/wifid enable)
[ "$wifi" = enabled ]
retry 10 waiting_for_map "$b" false
[ "$(docker exec "$b" /demo/bin/wifid status)" = enabled ]
echo 'B served local calls while waiting for the managed map.'
docker start "$relay1" "$fleet" >/dev/null
retry 10 relay_stats "$relay1" >/dev/null

before=$(retry 30 expect_level Ready)
expect_status 'A reads C safety state over TCP/TLS' "$before"
fused_status=$(docker exec "$c" /demo/bin/safetyd evaluate)
expect_status 'C receives D fused IMU data' "$fused_status"
if printf '%s\n' "$fused_status" | grep -q '"orientation_fresh":true' &&
    printf '%s\n' "$fused_status" | grep -q '"roll_radians":' &&
    printf '%s\n' "$fused_status" | grep -q '"pitch_radians":' &&
    printf '%s\n' "$fused_status" | grep -q '"yaw_radians":'; then
    printf 'D fused gyro and acceleration for C: %s\n' "$fused_status"
else
    printf 'C did not receive fused IMU output from D: %s\n' "$fused_status" >&2
    exit 1
fi
docker exec --env AMARCONNECT_SMOKE_MODE=reject --env AMARCONNECT_SMOKE_DERP_HOST="$relay2_host" \
    "$c" /demo/bin/smoke-fixture
set -- $(relay_stats "$relay2")
[ "$3" -gt 0 ]
echo 'relayd rejected an unlisted node.'
if ! timed_status 'C cold request over DERP'; then
    echo 'C cold request failed. Retrying the read as Tailcat reconnects.'
    retry 10 timed_status 'C retry over DERP'
fi
timed_status 'C warm request over DERP'
retry 5 mesh_forwarded "$relay1"
retry 5 mesh_forwarded "$relay2"
echo 'Both relays forwarded mesh packets while the peers used different relays.'
retry 30 docker exec "$c" grep -q 'robot health' /tmp/alertd.log
echo 'C alertd consumed the safety state over its local broker.'

relay_starts=$(docker inspect -f '{{.State.StartedAt}}' "$relay1" "$relay2")
probe_session "$relay1_host" r1-first
probe_session "$relay1_host" r1-second
probe_session "$relay2_host" r2-first
probe_session "$relay1_host" r1-authorized authorized-probe
probe_session "$relay2_host" r2-authorized authorized-probe
for probe in r1-first r1-second r2-first r1-authorized r2-authorized; do
    retry 5 probe_logged connected "$probe"
done
reload_allowlist 'allow_nodes = ["invalid-node-key"]'
retry 5 reload_logged "$relay1" 'DERP allowlist reload rejected'
retry 5 reload_logged "$relay2" 'DERP allowlist reload rejected'
timed_status 'C with an invalid relay allowlist rejected'
for probe in r1-first r1-second r2-first r1-authorized r2-authorized; do
    probe_still_connected "$probe"
done

reload_allowlist "allow_nodes = [\"$server_node_key\", \"$client_node_key\", \"$authorized_node_key\"]"
for probe in r1-first r1-second r2-first; do retry 5 probe_logged disconnected "$probe"; done
for host in "$relay1_host" "$relay2_host"; do
    docker exec --env AMARCONNECT_SMOKE_MODE=reject --env AMARCONNECT_SMOKE_DERP_HOST="$host" \
        --env AMARCONNECT_SMOKE_DERP_KEY=/demo/project/secrets/revocation-probe.key "$c" /demo/bin/smoke-fixture
done
for container in "$relay1" "$relay2"; do
    retry 5 reload_logged "$container" "DERP node denied.*node=$probe_node_key"
done
timed_status 'C through the mesh after revocation'

reload_allowlist "allow_nodes = [\"$server_node_key\", \"$client_node_key\", \"$probe_node_key\", \"$authorized_node_key\"]"
retry 5 reload_logged "$relay1" 'DERP allowlist reloaded.*nodes=4'
retry 5 reload_logged "$relay2" 'DERP allowlist reloaded.*nodes=4'
probe_session "$relay1_host" r1-restored
probe_session "$relay2_host" r2-restored
retry 5 probe_logged connected r1-restored
retry 5 probe_logged connected r2-restored
probe_still_connected r1-authorized
probe_still_connected r2-authorized
[ "$(docker inspect -f '{{.State.StartedAt}}' "$relay1" "$relay2")" = "$relay_starts" ]
echo 'Both relays reloaded admission and revoked existing sessions without restarting.'

docker network disconnect "$fallback_b" "$b"
sleep 3
during=$(retry 15 expect_level Degraded)
printf 'A observed degraded remote health: %s\n' "$during"
[ "$(docker exec "$b" /demo/bin/wifid status)" = enabled ]
local_motion=$(docker exec "$b" /demo/bin/motiond latest)
case "$local_motion" in
    *'"z_meters_per_second_squared":'*) printf 'B local accelerometer remained available: %s\n' "$local_motion" ;;
    *) printf 'B local acceleration unavailable during peer outage: %s\n' "$local_motion" >&2; exit 1 ;;
esac
echo 'B local services continued while its relay route was unavailable.'

docker network connect "$fallback_b" "$b"
after=$(retry 30 expect_level Ready)
printf 'A observed recovered robot health: %s\n' "$after"
[ "$before" != "$after" ]

docker stop -t 5 "$relay1" >/dev/null
[ "$(docker inspect -f '{{.State.ExitCode}}' "$relay1")" = 0 ]
retry 20 timed_status 'C after relay 1 loss, through relay 2'
retry 5 both_nodes_connected "$relay2"

docker stop -t 5 "$relay2" >/dev/null
[ "$(docker inspect -f '{{.State.ExitCode}}' "$relay2")" = 0 ]
relay_outage=$(docker exec "$c" /demo/bin/safetyd evaluate)
case "$relay_outage" in
    *'"level":"Degraded"'*) printf 'C reported degraded health during relay outage: %s\n' "$relay_outage" ;;
    *) printf 'Expected degraded health during relay outage: %s\n' "$relay_outage" >&2; exit 1 ;;
esac
[ "$(docker exec "$b" /demo/bin/wifid status)" = enabled ]
over_tcp=$(docker exec "$a" /demo/bin/operatord status)
case "$over_tcp" in
    *'"level":"Degraded"'*) printf 'A still read C health over TCP/TLS during relay outage: %s\n' "$over_tcp" ;;
    *) printf 'Expected A to see C degraded health over TCP/TLS: %s\n' "$over_tcp" >&2; exit 1 ;;
esac
docker start "$relay1" >/dev/null
retry 10 relay_stats "$relay1" >/dev/null
retry 20 timed_status 'C after relay 1 returns'
retry 5 both_nodes_connected "$relay1"

next_b=$(($(maps_applied "$b") + 1))
next_c=$(($(maps_applied "$c") + 1))
publish_map b "$relay1_host"
publish_map c "$relay1_host"
retry 10 map_applied "$b" "$next_b"
retry 10 map_applied "$c" "$next_c"
retry 10 timed_status 'C after both brokers load relay 1 as their only endpoint'

publish_map b
publish_map c
retry 10 waiting_for_map "$b" true
retry 10 waiting_for_map "$c" true
timed_status 'C with the invalid map rejected'
map_applied "$b" "$next_b"
map_applied "$c" "$next_c"

docker start "$relay2" >/dev/null
retry 10 relay_stats "$relay2" >/dev/null
publish_map c "$relay2_host"
retry 10 map_applied "$c" "$((next_c + 1))"
retry 10 timed_status 'C on relay 2 while B is still on relay 1'
publish_map b "$relay2_host"
retry 10 map_applied "$b" "$((next_b + 1))"
timed_status 'C first read after B moves to relay 2'
docker stop -t 5 "$relay1" >/dev/null
timed_status 'C after relay 1 is retired'
retry 5 both_nodes_connected "$relay2"

[ "$(docker inspect -f '{{.State.StartedAt}}' "$b" "$c")" = "$broker_starts" ]
[ "$(sha256sum "$tmp/b/project/secrets/server.private.json" "$tmp/c/project/secrets/"*)" = "$peer_files" ]
echo 'Both brokers stayed running with the same Tailcat identities and address.'
docker stop -t 8 "$b" "$c" >/dev/null
[ "$(docker inspect -f '{{.State.ExitCode}}' "$b")" = 0 ]
[ "$(docker inspect -f '{{.State.ExitCode}}' "$c")" = 0 ]
echo "All four example devices passed the smoke test."
