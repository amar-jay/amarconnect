#!/bin/sh
set -eu
umask 077

cd "$(dirname "$0")/../.."
go_bin=${GO:-go}
tmp=$(mktemp -d /tmp/amarconnect-c.XXXXXX)
pids=
cleanup() {
    for pid in $pids; do
        kill "$pid" 2>/dev/null || true
    done
    for pid in $pids; do
        wait "$pid" 2>/dev/null || true
    done
    rm -rf -- "$tmp"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

mkdir -p "$tmp/a" "$tmp/b/secrets" "$tmp/c/secrets"
"$go_bin" build -o "$tmp/connectc" ./cmd/connectc
"$tmp/connectc" certs --out "$tmp/tls" \
    device-a.amarconnect.test device-b.amarconnect.test device-c.amarconnect.test
client_node_key=$(AMARCONNECT_EXAMPLE_C_DIR="$tmp" GOWORK=off \
    "$go_bin" -C internal/transport/tailcat run "$PWD/examples/c/provision.go")

sed -e "s|/tmp/amarconnect-a|$tmp/a|g" -e 's|127.0.0.1:17443|127.0.0.1:17465|' \
    examples/a/project.toml >"$tmp/a/project.toml"
sed "s|/tmp/amarconnect-c.sock|$tmp/c.sock|" examples/c/project.toml >"$tmp/c/project.toml"
sed -e "s|@RUN_DIR@|$tmp|g" -e "s|@CLIENT_NODE_KEY@|$client_node_key|" \
    examples/c/receiver.toml.in >"$tmp/b/project.toml"

make connectd-lite connectd-full GO="$go_bin" BIN_DIR="$tmp/bin"
make -C examples/a build GO="$go_bin" BIN_DIR="$tmp/bin"
make -C examples/b build GO="$go_bin" BIN_DIR="$tmp/bin"
make -C examples/c build GO="$go_bin" BIN_DIR="$tmp/bin"

start() {
    device=$1
    program=$2
    shift 2
    (cd "$tmp/$device" && exec "$tmp/bin/$program" "$@") >"$tmp/$device/$program.log" 2>&1 &
    started_pid=$!
    pids="$started_pid $pids"
}

wait_for_socket() {
    socket=$1
    pid=$2
    log=$3
    for attempt in $(seq 1 100); do
        if [ -S "$socket" ]; then
            return 0
        fi
        if ! kill -0 "$pid" 2>/dev/null; then
            break
        fi
        sleep 0.1
    done
    printf 'Timed out waiting for %s\n' "$socket" >&2
    cat "$log" >&2
    return 1
}

start b connectd-full --config project.toml
wait_for_socket "$tmp/b.sock" "$started_pid" "$tmp/b/connectd-full.log"
start a connectd-lite --config project.toml
wait_for_socket "$tmp/a.sock" "$started_pid" "$tmp/a/connectd-lite.log"
start c connectd-full --config project.toml
wait_for_socket "$tmp/c.sock" "$started_pid" "$tmp/c/connectd-full.log"

start b wifid serve
wait_for_socket "$tmp/wifid.sock" "$started_pid" "$tmp/b/wifid.log"
start b motiond publish
start a hellod serve
wait_for_socket "$tmp/a-hellod.sock" "$started_pid" "$tmp/a/hellod.log"

wifi=$(cd "$tmp/b" && "$tmp/bin/wifid" enable)
[ "$wifi" = enabled ]
start c monitord watch
monitor_pid=$started_pid

# A can keep reading over TCP/TLS while C uses Tailcat.
for attempt in 1 2 3 4 5; do
    if status=$(cd "$tmp/a" && "$tmp/bin/hellod" status 2>"$tmp/status.log"); then
        break
    fi
    sleep 1
done
case "${status-}" in
    *'"wifi_enabled":true'*'"acceleration_z":'*) printf 'A over TCP/TLS: %s\n' "$status" ;;
    *)
        cat "$tmp/status.log" "$tmp/a/connectd-lite.log" "$tmp/b/connectd-full.log" >&2
        echo "Device A did not receive status over TCP/TLS." >&2
        exit 1
        ;;
esac

# The first Tailcat read may wait for a cold relay connection.
for attempt in $(seq 1 45); do
    if sample=$(grep -m 1 '^{"wifi_enabled":true,.*"acceleration_z":' "$tmp/c/monitord.log"); then
        printf 'C over Tailcat: %s\n' "$sample"
        exit 0
    fi
    if ! kill -0 "$monitor_pid" 2>/dev/null; then
        break
    fi
    sleep 1
done

cat "$tmp/c/monitord.log" "$tmp/c/connectd-full.log" "$tmp/b/connectd-full.log" >&2
echo "Device C did not receive status over Tailcat." >&2
exit 1
