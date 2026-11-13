#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
[ -f certs/server.crt ] && [ -f certs/server.key ] || ./gen-certs.sh
docker compose up -d --build
echo -n "Waiting for Asterisk/PJSIP"
for _ in $(seq 1 90); do
  if docker compose exec -T asterisk asterisk -rx "pjsip show endpoints" 2>/dev/null | grep -q "1003"; then
    echo " ready."; exit 0
  fi
  echo -n "."; sleep 1
done
echo; echo "Timed out waiting for Asterisk" >&2
docker compose logs --tail=50 asterisk >&2 || true
exit 1
