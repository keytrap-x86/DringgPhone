#!/usr/bin/env bash
# Creates the trial TLS material for the phone side:
#   certs/ca/ca.crt       private CA certificate  -> the iOS app embeds THIS file as its CA bundle
#   certs/ca/ca.key       private CA key          -> keep it private (only used to re-issue server certs)
#   certs/server/server.crt + server.key          -> mounted into the gateway container
# SANs: PUBLIC_ADDRESS (+ TLS_SAN_EXTRA, comma list such as DNS:mac.example,IP:10.8.0.2) from gateway.env.
# Re-running re-issues the server certificate with the existing CA; --new-ca also replaces the CA
# (the app must then embed the new ca.crt).
# Env overrides (used by the tests): GATEWAY_ENV=path, CERT_DIR=path.
set -euo pipefail
cd "$(dirname "$0")"
ENV_FILE=${GATEWAY_ENV:-gateway.env}
OUT=${CERT_DIR:-certs}
[ -r "$ENV_FILE" ] || { echo "$ENV_FILE not found (copy gateway.env.example first)" >&2; exit 1; }
getv() { sed -nE "s/^[[:space:]]*$1=[\"']?([^\"']*)[\"']?[[:space:]]*$/\1/p" "$ENV_FILE" | tail -1; }
PUBLIC_ADDRESS=$(getv PUBLIC_ADDRESS); TLS_SAN_EXTRA=$(getv TLS_SAN_EXTRA)
[ -n "$PUBLIC_ADDRESS" ] || { echo "PUBLIC_ADDRESS is empty in $ENV_FILE" >&2; exit 1; }
san_of() { if [[ "$1" =~ ^[0-9.]+$ || "$1" == *:* ]]; then echo "IP:$1"; else echo "DNS:$1"; fi; }
SAN=$(san_of "$PUBLIC_ADDRESS")
[ -n "$TLS_SAN_EXTRA" ] && SAN="$SAN,$TLS_SAN_EXTRA"

umask 077
mkdir -p "$OUT/ca" "$OUT/server"
if [ "${1:-}" = --new-ca ] || [ ! -s "$OUT/ca/ca.key" ]; then
  openssl genrsa -out "$OUT/ca/ca.key" 3072 2>/dev/null
  openssl req -x509 -new -key "$OUT/ca/ca.key" -sha256 -days 3650 -subj "/CN=Dringg Push Gateway Trial CA" \
    -addext "basicConstraints=critical,CA:TRUE,pathlen:0" -addext "keyUsage=critical,keyCertSign,cRLSign" \
    -out "$OUT/ca/ca.crt"
  echo "New CA created: $OUT/ca/ca.crt (embed this file in the app)"
fi
openssl genrsa -out "$OUT/server/server.key" 2048 2>/dev/null
openssl req -new -key "$OUT/server/server.key" -subj "/CN=$PUBLIC_ADDRESS" -out "$OUT/server/server.csr"
printf 'subjectAltName=%s\nextendedKeyUsage=serverAuth\nkeyUsage=critical,digitalSignature,keyEncipherment\nbasicConstraints=critical,CA:FALSE\n' "$SAN" > "$OUT/server/server.ext"
# 397 days: within Apple's limit for TLS server certificates.
openssl x509 -req -in "$OUT/server/server.csr" -CA "$OUT/ca/ca.crt" -CAkey "$OUT/ca/ca.key" -CAcreateserial \
  -days 397 -sha256 -extfile "$OUT/server/server.ext" -out "$OUT/server/server.crt" 2>/dev/null
rm -f "$OUT/server/server.csr" "$OUT/server/server.ext" "$OUT/ca/ca.srl"
# Keys stay 600. Docker Desktop (macOS/Windows) lets the container user read them; on a Linux host
# run: sudo chown 100 certs/server/server.key secrets/*.p8 (uid 100 = "asterisk" in the image).
chmod 644 "$OUT/ca/ca.crt" "$OUT/server/server.crt"; chmod 600 "$OUT/server/server.key" "$OUT/ca/ca.key"; chmod 700 "$OUT/ca"
chmod 755 "$OUT" "$OUT/server"
echo "Server certificate issued for $SAN -> $OUT/server/"
