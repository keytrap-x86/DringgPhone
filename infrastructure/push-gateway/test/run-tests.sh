#!/usr/bin/env bash
# Push gateway integration tests (real SIP: Asterisk provider + gateway, SIPp and dringg-cli as phone/caller,
# nghttpd as APNs stand-in). Host needs: docker, sipp (with TLS), python3, a built dringg-cli
# (build/cli/tools/dringg-cli/dringg-cli or DRINGG_CLI=path).
#   ./run-tests.sh            prepare, start, run all scenarios, stop (exit code = failures)
#   ./run-tests.sh --keep     leave the containers running afterwards
#   ./run-tests.sh a d        run only the named scenarios
# When other suites share the machine, run it under the shared lock (lockf <lockfile> ./run-tests.sh).
# The provider fixture passwords come from infrastructure/sip-test-server/test-accounts.env and are
# never printed.
set -euo pipefail
cd "$(dirname "$0")"
HERE=$(pwd)
ROOT=$(cd ../../.. && pwd)
KEEP=0; ARGS=()
for a in "$@"; do if [ "$a" = --keep ]; then KEEP=1; else ARGS+=("$a"); fi; done
export DRINGG_CLI=${DRINGG_CLI:-$ROOT/build/cli/tools/dringg-cli/dringg-cli}
command -v sipp >/dev/null || { echo "sipp not found" >&2; exit 2; }
[ -x "$DRINGG_CLI" ] || { echo "dringg-cli not found at $DRINGG_CLI (pnpm cli:build)" >&2; exit 2; }

compose() { docker compose -f "$HERE/docker-compose.yml" "$@"; }

prepare() {
  umask 077
  rm -rf work; mkdir -p work/secrets work/mock work/logs work/provider-certs
  # Test-only APNs signing key (P-256, PKCS#8 like Apple's .p8) and its public key for verification.
  docker build -q -t dringg-push-test-apns-mock:local -f Dockerfile.apns-mock . >/dev/null
  docker run --rm -v "$HERE/work:/w" dringg-push-test-apns-mock:local sh -c '
    openssl ecparam -name prime256v1 -genkey -noout 2>/dev/null | openssl pkcs8 -topk8 -nocrypt -out /w/secrets/AuthKey_TEST.p8 &&
    openssl pkey -in /w/secrets/AuthKey_TEST.p8 -pubout -out /w/mock/apns-pub.pem && chmod 600 /w/secrets/AuthKey_TEST.p8'
  # TLS: gateway (SAN 127.0.0.1), APNs mock (SAN apns-mock), provider (unused TLS transport).
  printf 'PUBLIC_ADDRESS=127.0.0.1\nTLS_SAN_EXTRA=DNS:localhost\n' > work/certs.env
  GATEWAY_ENV="$HERE/work/certs.env" CERT_DIR="$HERE/work/certs" ../gen-cert.sh >/dev/null
  printf 'PUBLIC_ADDRESS=apns-mock\n' > work/mock-certs.env
  GATEWAY_ENV="$HERE/work/mock-certs.env" CERT_DIR="$HERE/work/mock/certs" ../gen-cert.sh >/dev/null
  cp work/mock/certs/ca/ca.crt work/secrets/apns-ca.crt
  cp work/certs/server/server.crt work/certs/server/server.key work/provider-certs/
  cp work/certs/ca/ca.crt work/provider-certs/ca.crt
  # SIPp's TLS client certificate (SIPp loads one even as a client; the gateway does not verify it).
  openssl req -x509 -newkey rsa:2048 -nodes -keyout work/sipp.key -out work/sipp.crt -subj /CN=sipp-phone -days 2 2>/dev/null
  # Gateway config: provider account 1002 of the fixture, phone credentials random per run.
  openssl rand -hex 16 > work/phone.pass
  (
    set -a; . ../../sip-test-server/test-accounts.env; set +a
    cat > work/gateway.env <<EOF
PROVIDER_HOST=172.30.231.10
PROVIDER_PORT=5060
PROVIDER_TRANSPORT=udp
PROVIDER_USERNAME=1002
PROVIDER_PASSWORD=$EXT1002_PASSWORD
OUTBOUND_CALLER_ID="Gateway Test" <1002>
PHONE_USERNAME=iphone
PHONE_PASSWORD=$(cat work/phone.pass)
PUBLIC_ADDRESS=127.0.0.1
PUBLIC_TLS_PORT=15061
RTP_PORT_START=21000
RTP_PORT_END=21019
APNS_ENVIRONMENT=sandbox
APNS_BASE_URL=https://apns-mock:8443
APNS_CA_FILE=apns-ca.crt
APNS_TEAM_ID=TEAMID1234
APNS_KEY_ID=KEYID12345
APNS_KEY_FILE=AuthKey_TEST.p8
APNS_BUNDLE_ID=ch.dringg.test
PUSH_WAIT_SECONDS=15
AUTH_FAIL_LIMIT=5
AUTH_FAIL_WINDOW_SECONDS=60
AUTH_BAN_SECONDS=300
LOG_SIP_DEBUG=1
EOF
  )
  # Files stay 0600: Docker Desktop maps bind-mount ownership to the container user. On a Linux host
  # run the suite as a user whose files uid 100 can read, or chown them first.
}

start() {
  compose down -v --remove-orphans >/dev/null 2>&1 || true
  compose up -d --build
  echo -n "waiting for the gateway's registration at the provider"
  for _ in $(seq 1 90); do
    if docker exec dringg-pgw-test-gateway asterisk -rx "pjsip show registrations" 2>/dev/null | grep -q "Registered"; then
      echo " ok"; return 0
    fi
    echo -n "."; sleep 1
  done
  echo; compose logs --tail=60 >&2; return 1
}

collect() {
  for s in provider gateway apns-mock; do compose logs --no-color "$s" > "work/logs/$s.log" 2>&1 || true; done
}

prepare
start
rc=0
python3 "$HERE/scenarios.py" "${ARGS[@]+"${ARGS[@]}"}" || rc=$?
collect
if [ "$KEEP" = 0 ]; then compose down -v --remove-orphans >/dev/null 2>&1 || true; fi
echo "logs: $HERE/work/logs"
exit "$rc"
