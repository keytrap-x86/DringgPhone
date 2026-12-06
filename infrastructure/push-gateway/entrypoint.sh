#!/bin/bash
# Push gateway entrypoint (runs as the unprivileged "asterisk" user).
# 1. Reads /etc/dringg/gateway.env (mounted read-only; never sourced, only known keys accepted).
# 2. Validates values, renders /opt/dringg/templates/* into /etc/asterisk (mode 600).
# 3. Copies the TLS certificate and the APNs key to private locations.
# 4. Starts the event watcher (device tokens, auth-failure bans) and runs Asterisk in the foreground.
# Secrets are never printed; errors name the key, not the value.
set -euo pipefail
shopt -u patsub_replacement 2>/dev/null || true   # bash 5.2: '&' must stay literal in ${x//a/b}
umask 077

ENV_FILE=/etc/dringg/gateway.env
TEMPLATES=/opt/dringg/templates
RUN_DIR=/run/dringg
STATE_DIR=/var/lib/dringg
# shellcheck source=scripts/dg-common.sh
. /opt/dringg/scripts/dg-common.sh

die() { dg_log "FATAL: $*"; exit 1; }

KNOWN_KEYS="PROVIDER_HOST PROVIDER_PORT PROVIDER_TRANSPORT PROVIDER_DOMAIN PROVIDER_USERNAME PROVIDER_AUTH_USERNAME
PROVIDER_PASSWORD PROVIDER_MATCH PROVIDER_REGISTER_EXPIRY PROVIDER_SRTP PROVIDER_CODECS OUTBOUND_CALLER_ID
TRUNK_EXTERNAL_ADDRESS TRUNK_LOCAL_NET
PHONE_USERNAME PHONE_PASSWORD PHONE_CODECS PHONE_QUALIFY_SECONDS
PUBLIC_ADDRESS PUBLISH_ADDRESS PUBLIC_TLS_PORT RTP_PORT_START RTP_PORT_END TLS_SAN_EXTRA
APNS_ENVIRONMENT APNS_BASE_URL APNS_CA_FILE APNS_TEAM_ID APNS_KEY_ID APNS_KEY_FILE APNS_BUNDLE_ID APNS_EXPIRATION_SECONDS
PUSH_WAIT_SECONDS RING_TIMEOUT_SECONDS AUTH_FAIL_LIMIT AUTH_FAIL_WINDOW_SECONDS AUTH_BAN_SECONDS AUTH_BAN_EXEMPT
LOG_SIP_DEBUG"

[ -r "$ENV_FILE" ] || die "$ENV_FILE is missing or unreadable (copy gateway.env.example to gateway.env)"
while IFS= read -r line || [ -n "$line" ]; do
  line=${line%$'\r'}
  case "$line" in ''|'#'*) continue ;; esac
  [[ "$line" =~ ^[[:space:]]*([A-Z0-9_]+)=(.*)$ ]] || die "gateway.env: unparsable line (expected KEY=value)"
  key=${BASH_REMATCH[1]}; val=${BASH_REMATCH[2]}
  # strip one level of matching quotes
  if [[ "$val" =~ ^\"(.*)\"$ ]] || [[ "$val" =~ ^\'(.*)\'$ ]]; then val=${BASH_REMATCH[1]}; fi
  case " ${KNOWN_KEYS//$'\n'/ } " in *" $key "*) printf -v "$key" '%s' "$val" ;; *) dg_log "gateway.env: ignoring unknown key $key" ;; esac
done < "$ENV_FILE"

# ---- defaults ----
: "${PROVIDER_PORT:=5060}" "${PROVIDER_TRANSPORT:=udp}" "${PROVIDER_DOMAIN:=}" "${PROVIDER_AUTH_USERNAME:=}"
: "${PROVIDER_MATCH:=}" "${PROVIDER_REGISTER_EXPIRY:=300}" "${PROVIDER_SRTP:=no}" "${PROVIDER_CODECS:=ulaw,alaw,g722}"
: "${OUTBOUND_CALLER_ID:=}" "${TRUNK_EXTERNAL_ADDRESS:=}" "${TRUNK_LOCAL_NET:=}"
: "${PHONE_CODECS:=opus,g722,ulaw,alaw}" "${PHONE_QUALIFY_SECONDS:=30}"
: "${PUBLIC_TLS_PORT:=5061}" "${RTP_PORT_START:=20000}" "${RTP_PORT_END:=20019}"
: "${APNS_ENVIRONMENT:=sandbox}" "${APNS_BASE_URL:=}" "${APNS_CA_FILE:=}" "${APNS_KEY_FILE:=AuthKey.p8}"
: "${APNS_EXPIRATION_SECONDS:=30}" "${PUSH_WAIT_SECONDS:=15}" "${RING_TIMEOUT_SECONDS:=45}"
: "${AUTH_FAIL_LIMIT:=5}" "${AUTH_FAIL_WINDOW_SECONDS:=60}" "${AUTH_BAN_SECONDS:=900}" "${AUTH_BAN_EXEMPT:=}"
: "${LOG_SIP_DEBUG:=0}"
[ -n "$PROVIDER_DOMAIN" ] || PROVIDER_DOMAIN=${PROVIDER_HOST:-}
[ -n "$PROVIDER_AUTH_USERNAME" ] || PROVIDER_AUTH_USERNAME=${PROVIDER_USERNAME:-}

# ---- validation (messages name the key, never the value of a secret) ----
req() { for k in "$@"; do [ -n "${!k:-}" ] || die "gateway.env: $k is required"; done; }
re()  { local k=$1 pat=$2 what=$3; [[ "${!k}" =~ $pat ]] || die "gateway.env: $k must be $what"; }
int() { local k=$1 lo=$2 hi=$3; re "$k" '^[0-9]+$' "a number"; [ "${!k}" -ge "$lo" ] && [ "${!k}" -le "$hi" ] || die "gateway.env: $k must be between $lo and $hi"; }
req PROVIDER_HOST PROVIDER_USERNAME PROVIDER_PASSWORD PHONE_USERNAME PHONE_PASSWORD PUBLIC_ADDRESS \
    APNS_TEAM_ID APNS_KEY_ID APNS_BUNDLE_ID
HOSTRE='^[A-Za-z0-9.:-]+$'
re PROVIDER_HOST "$HOSTRE" "a host name or IP address"
re PROVIDER_DOMAIN "$HOSTRE" "a host name or IP address"
re PUBLIC_ADDRESS "$HOSTRE" "a host name or IP address"
re PROVIDER_USERNAME '^[A-Za-z0-9_.+%-]{1,64}$' "letters, digits or _.+%-"
re PROVIDER_AUTH_USERNAME '^[A-Za-z0-9_.+%@-]{1,64}$' "letters, digits or _.+%@-"
re PHONE_USERNAME '^[A-Za-z0-9_.-]{1,32}$' "1-32 letters, digits or _.-"
case "$PHONE_USERNAME" in dringg-*) die "gateway.env: PHONE_USERNAME must not start with dringg-" ;; esac
re PROVIDER_TRANSPORT '^(udp|tcp|tls)$' "udp, tcp or tls"
re PROVIDER_SRTP '^(no|optional|yes)$' "no, optional or yes"
re PROVIDER_CODECS '^[a-z0-9,]+$' "a comma list of codec names"
re PHONE_CODECS '^[a-z0-9,]+$' "a comma list of codec names"
re PROVIDER_MATCH '^[0-9A-Za-z.:/,-]*$' "a comma list of IPs/CIDRs/hosts"
re AUTH_BAN_EXEMPT '^[0-9A-Fa-f.:/,]*$' "a comma list of IPs/CIDRs"
re TRUNK_EXTERNAL_ADDRESS '^[A-Za-z0-9.:-]*$' "a host name or IP address"
re TRUNK_LOCAL_NET '^[0-9A-Fa-f.:/,]*$' "a comma list of CIDRs"
re OUTBOUND_CALLER_ID '^[A-Za-z0-9 "<>+._@:-]*$' 'like "Name" <+41790000000> (no , ; $ { } [ ])'
re APNS_ENVIRONMENT '^(sandbox|production)$' "sandbox or production"
re APNS_TEAM_ID '^[A-Z0-9]{10}$' "the 10-character Team ID"
re APNS_KEY_ID '^[A-Z0-9]{10}$' "the 10-character Key ID"
re APNS_BUNDLE_ID '^[A-Za-z0-9.-]+$' "a bundle id like ch.example.dringg"
re APNS_KEY_FILE '^[A-Za-z0-9._-]+$' "a file name inside secrets/"
re APNS_BASE_URL '^(https://[A-Za-z0-9.:-]+(:[0-9]+)?)?$' "empty or https://host[:port]"
re APNS_CA_FILE '^[A-Za-z0-9._-]*$' "empty or a file name inside secrets/"
int PROVIDER_PORT 1 65535; int PUBLIC_TLS_PORT 1 65535; int RTP_PORT_START 1024 65000; int RTP_PORT_END 1025 65535
[ $((RTP_PORT_END - RTP_PORT_START)) -ge 3 ] || die "gateway.env: RTP range needs at least 4 ports"
int PROVIDER_REGISTER_EXPIRY 60 3600; int PHONE_QUALIFY_SECONDS 0 3600; int APNS_EXPIRATION_SECONDS 0 3600
int PUSH_WAIT_SECONDS 1 60; int RING_TIMEOUT_SECONDS 5 300
int AUTH_FAIL_LIMIT 1 1000; int AUTH_FAIL_WINDOW_SECONDS 1 86400; int AUTH_BAN_SECONDS 1 604800
re LOG_SIP_DEBUG '^[01]$' "0 or 1"
for k in PROVIDER_PASSWORD PHONE_PASSWORD; do
  [[ "${!k}" != *'\'* ]] || die "gateway.env: $k must not contain a backslash"
done
[ "${#PHONE_PASSWORD}" -ge 16 ] || die "gateway.env: PHONE_PASSWORD must be at least 16 characters"

# ---- derived values ----
case "$PROVIDER_TRANSPORT" in udp) URI_TRANSPORT="" ;; *) URI_TRANSPORT=";transport=$PROVIDER_TRANSPORT" ;; esac
case "$PROVIDER_SRTP" in
  no) TRUNK_MEDIA_ENCRYPTION="media_encryption=no" ;;
  optional) TRUNK_MEDIA_ENCRYPTION=$'media_encryption=sdes\nmedia_encryption_optimistic=yes' ;;
  yes) TRUNK_MEDIA_ENCRYPTION=$'media_encryption=sdes\nmedia_encryption_optimistic=no' ;;
esac
TRUNK_TRANSPORT_EXTRA=""
if [ "$PROVIDER_TRANSPORT" = tls ]; then
  TRUNK_TRANSPORT_EXTRA+=$'method=tlsv1_2\nverify_server=yes\nca_list_file=/etc/ssl/certs/ca-certificates.crt\n'
  TRUNK_TRANSPORT_EXTRA+=$'cert_file=/etc/asterisk/keys/server.crt\npriv_key_file=/etc/asterisk/keys/server.key\n'
fi
if [ -n "$TRUNK_EXTERNAL_ADDRESS" ]; then
  TRUNK_TRANSPORT_EXTRA+="external_signaling_address=$TRUNK_EXTERNAL_ADDRESS"$'\n'
  TRUNK_TRANSPORT_EXTRA+="external_media_address=$TRUNK_EXTERNAL_ADDRESS"$'\n'
  IFS=, read -ra nets <<< "${TRUNK_LOCAL_NET:-10.0.0.0/8,172.16.0.0/12,192.168.0.0/16}"
  for n in "${nets[@]}"; do [ -n "$n" ] && TRUNK_TRANSPORT_EXTRA+="local_net=$n"$'\n'; done
fi
TRUNK_MATCH=$PROVIDER_HOST; [ -n "$PROVIDER_MATCH" ] && TRUNK_MATCH="$TRUNK_MATCH,$PROVIDER_MATCH"
esc_conf() { local v=$1; printf '%s' "${v//;/\\;}"; }   # ';' starts a comment in Asterisk configs
PROVIDER_PASSWORD_CONF=$(esc_conf "$PROVIDER_PASSWORD")
PHONE_PASSWORD_CONF=$(esc_conf "$PHONE_PASSWORD")
PUSH_WAIT_TICKS=$((PUSH_WAIT_SECONDS * 4))
AMI_SECRET=$(openssl rand -hex 24)
if [ "$PHONE_QUALIFY_SECONDS" -gt 0 ]; then PHONE_QUALIFY_TIMEOUT=3; else PHONE_QUALIFY_TIMEOUT=0; fi

# ---- TLS certificate for the phone side ----
for f in server.crt server.key; do
  [ -r "/etc/dringg/certs/$f" ] || die "certs/server/$f missing or unreadable: run ./gen-cert.sh first"
  cp "/etc/dringg/certs/$f" "/etc/asterisk/keys/$f"
done
chmod 600 /etc/asterisk/keys/*

# ---- APNs key (copied to a private runtime file; never logged) ----
[ -r "/etc/dringg/secrets/$APNS_KEY_FILE" ] || die "secrets/$APNS_KEY_FILE missing or unreadable"
cp "/etc/dringg/secrets/$APNS_KEY_FILE" "$RUN_DIR/apns.p8"
openssl pkey -in "$RUN_DIR/apns.p8" -noout 2>/dev/null || die "secrets/$APNS_KEY_FILE is not a readable PKCS#8 private key"
if [ -n "$APNS_CA_FILE" ]; then
  [ -r "/etc/dringg/secrets/$APNS_CA_FILE" ] || die "secrets/$APNS_CA_FILE missing"
  cp "/etc/dringg/secrets/$APNS_CA_FILE" "$RUN_DIR/apns-ca.crt"
fi
if [ -z "$APNS_BASE_URL" ]; then
  if [ "$APNS_ENVIRONMENT" = production ]; then APNS_BASE_URL=https://api.push.apple.com
  else APNS_BASE_URL=https://api.sandbox.push.apple.com; fi
fi

# ---- runtime settings for the helper scripts (no SIP passwords in here) ----
{
  printf 'PHONE_USERNAME=%q\nAPNS_BASE_URL=%q\nAPNS_TEAM_ID=%q\nAPNS_KEY_ID=%q\nAPNS_BUNDLE_ID=%q\n' \
    "$PHONE_USERNAME" "$APNS_BASE_URL" "$APNS_TEAM_ID" "$APNS_KEY_ID" "$APNS_BUNDLE_ID"
  printf 'APNS_EXPIRATION_SECONDS=%q\nAPNS_CA=%q\nAMI_SECRET=%q\n' \
    "$APNS_EXPIRATION_SECONDS" "$([ -n "$APNS_CA_FILE" ] && echo "$RUN_DIR/apns-ca.crt")" "$AMI_SECRET"
  printf 'AUTH_FAIL_LIMIT=%q\nAUTH_FAIL_WINDOW_SECONDS=%q\nAUTH_BAN_SECONDS=%q\nAUTH_BAN_EXEMPT=%q\nTRUNK_MATCH=%q\n' \
    "$AUTH_FAIL_LIMIT" "$AUTH_FAIL_WINDOW_SECONDS" "$AUTH_BAN_SECONDS" "$AUTH_BAN_EXEMPT" "$TRUNK_MATCH"
} > "$RUN_DIR/runtime.env"

# ---- render Asterisk configuration ----
VARS="PROVIDER_HOST PROVIDER_PORT PROVIDER_TRANSPORT PROVIDER_DOMAIN PROVIDER_USERNAME PROVIDER_AUTH_USERNAME
PROVIDER_PASSWORD_CONF PROVIDER_REGISTER_EXPIRY PROVIDER_CODECS URI_TRANSPORT TRUNK_MEDIA_ENCRYPTION TRUNK_TRANSPORT_EXTRA
TRUNK_MATCH OUTBOUND_CALLER_ID PHONE_USERNAME PHONE_PASSWORD_CONF PHONE_CODECS PHONE_QUALIFY_SECONDS PHONE_QUALIFY_TIMEOUT
PUBLIC_ADDRESS PUBLIC_TLS_PORT RTP_PORT_START RTP_PORT_END PUSH_WAIT_TICKS RING_TIMEOUT_SECONDS AMI_SECRET"
for tpl in "$TEMPLATES"/*.conf; do
  out=/etc/asterisk/$(basename "$tpl")
  text=$(<"$tpl")
  check=$text
  for k in $VARS; do check=${check//"@@$k@@"/}; done
  [[ "$check" != *'@@'* ]] || die "template $(basename "$tpl") has an unknown placeholder"
  for k in $VARS; do text=${text//"@@$k@@"/${!k}}; done
  printf '%s\n' "$text" > "$out"
done
: > /etc/asterisk/pjsip_ban.conf   # filled by dg-watch while bans are active
chmod 600 /etc/asterisk/*.conf

mkdir -p "$STATE_DIR"
dg_log "starting: provider=$PROVIDER_HOST:$PROVIDER_PORT/$PROVIDER_TRANSPORT phone=$PHONE_USERNAME (TLS only) public=$PUBLIC_ADDRESS:$PUBLIC_TLS_PORT rtp=$RTP_PORT_START-$RTP_PORT_END apns=$APNS_BASE_URL wait=${PUSH_WAIT_SECONDS}s"
if [ -s "$STATE_DIR/device.json" ]; then
  dg_log "stored device token: $(dg_redact "$(jq -r .token "$STATE_DIR/device.json" 2>/dev/null)")"
else
  dg_log "no device token stored yet (the app sends it on its first REGISTER)"
fi

/opt/dringg/scripts/dg-watch &
if [ "$LOG_SIP_DEBUG" = 1 ]; then
  dg_log "WARNING: LOG_SIP_DEBUG=1 logs full SIP messages (call tokens, digest data). Test use only."
  ( for _ in $(seq 1 60); do asterisk -rx "pjsip set logger on" >/dev/null 2>&1 && break; sleep 1; done ) &
fi
exec asterisk -f -n -q
