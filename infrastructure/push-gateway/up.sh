#!/usr/bin/env bash
# Builds and starts the gateway, then waits until the phone transport is up.
set -euo pipefail
cd "$(dirname "$0")"
[ -f gateway.env ] || { echo "gateway.env missing: cp gateway.env.example gateway.env and fill it in" >&2; exit 1; }
[ -s certs/server/server.crt ] || ./gen-cert.sh
mkdir -p secrets
# Only these four values are handed to docker compose (port publishing); everything else, including
# all secrets, is read by the container from the mounted file.
getv() { sed -nE "s/^[[:space:]]*$1=[\"']?([^\"']*)[\"']?[[:space:]]*$/\1/p" gateway.env | tail -1; }
for k in PUBLISH_ADDRESS PUBLIC_TLS_PORT RTP_PORT_START RTP_PORT_END; do
  v=$(getv "$k"); [ -n "$v" ] && export "$k=$v"
done
docker compose up -d --build
echo -n "Waiting for the gateway"
for _ in $(seq 1 60); do
  if docker exec dringg-push-gateway asterisk -rx "pjsip show transports" 2>/dev/null | grep -q transport-phone-tls; then
    echo " ready."; docker exec dringg-push-gateway /opt/dringg/scripts/dg-admin status; exit 0
  fi
  echo -n "."; sleep 1
done
echo; echo "Timed out; last log lines:" >&2; docker compose logs --tail=40 gateway >&2 || true; exit 1
