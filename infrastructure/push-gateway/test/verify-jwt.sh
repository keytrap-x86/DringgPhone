#!/bin/bash
# TEST ONLY. verify-jwt.sh JWT_FILE PUBLIC_KEY_PEM
# Prints the decoded JWT header and claims (one JSON object each) and "SIGNATURE_OK" or "SIGNATURE_BAD".
# The ES256 signature (raw r||s) is converted back to DER for openssl.
set -euo pipefail
IFS=. read -r h c s < "$1"
b64d() { local x; x=$(printf '%s' "$1" | tr '_-' '/+'); while [ $(( ${#x} % 4 )) -ne 0 ]; do x="$x="; done; printf '%s' "$x" | base64 -d; }
b64d "$h"; echo; b64d "$c"; echo
sig=$(b64d "$s" | od -An -v -tx1 | tr -d ' \n')
[ ${#sig} -eq 128 ] || { echo "SIGNATURE_BAD (length ${#sig})"; exit 1; }
der_int() { local x=$1; while [ ${#x} -gt 2 ] && [ "${x:0:2}" = 00 ]; do x=${x:2}; done
            [ $((16#${x:0:2})) -ge 128 ] && x="00$x"; printf '02%02x%s' $(( ${#x} / 2 )) "$x"; }
body="$(der_int "${sig:0:64}")$(der_int "${sig:64:64}")"
der="30$(printf '%02x' $(( ${#body} / 2 )))$body"
tmp=$(mktemp)
for ((i = 0; i < ${#der}; i += 2)); do printf "\\x${der:i:2}"; done > "$tmp"
if printf '%s.%s' "$h" "$c" | openssl dgst -sha256 -verify "$2" -signature "$tmp" >/dev/null 2>&1; then echo SIGNATURE_OK
else echo SIGNATURE_BAD; fi
rm -f "$tmp"
