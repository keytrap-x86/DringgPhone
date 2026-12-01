#!/bin/sh
# Renders config templates (only the listed env vars are substituted, so
# dialplan ${EXTEN} etc. are untouched) and runs Asterisk in the foreground.
set -eu
VARS='$EXT1001_PASSWORD $EXT1002_PASSWORD $EXT1003_PASSWORD $EXT1004_PASSWORD $EXT1005_PASSWORD $EXTERNAL_ADDRESS'
: "${EXTERNAL_ADDRESS:=127.0.0.1}"; export EXTERNAL_ADDRESS
for f in /opt/asterisk-templates/*.conf; do
  envsubst "$VARS" < "$f" > "/etc/asterisk/$(basename "$f")"
done
mkdir -p /etc/asterisk/keys
cp /etc/asterisk/certs-src/* /etc/asterisk/keys/ 2>/dev/null || echo "WARNING: no TLS certs mounted; TLS transport will not work"
chmod 600 /etc/asterisk/keys/* 2>/dev/null || true
exec asterisk -f -U root -G root -vvv
