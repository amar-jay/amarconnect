#!/bin/sh
set -eu
umask 077

cd "$(dirname "$0")"
if [ -e tls ]; then
    echo "TLS directory already exists. Reusing example certificates." >&2
    exit 0
fi

tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir "$tmp/tls"
openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days 30 \
    -subj '/CN=Amarconnect example CA' \
    -addext 'keyUsage=critical,keyCertSign,cRLSign' \
    -keyout "$tmp/ca.key" -out "$tmp/tls/ca.pem"

for device in device-a device-b; do
    identity="$device.amarconnect.test"
    openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$identity" \
        -keyout "$tmp/tls/$device.key" -out "$tmp/$device.csr"
    printf 'subjectAltName=DNS:%s\nextendedKeyUsage=serverAuth,clientAuth\n' \
        "$identity" > "$tmp/extensions"
    openssl x509 -req -in "$tmp/$device.csr" \
        -CA "$tmp/tls/ca.pem" -CAkey "$tmp/ca.key" -CAserial "$tmp/ca.srl" -CAcreateserial \
        -days 30 -sha256 -extfile "$tmp/extensions" -out "$tmp/tls/$device.pem"
done

mv "$tmp/tls" tls
