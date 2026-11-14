# Shared helpers for the gateway scripts (sourced, not executed).
# Logging goes to the container log (stdout of PID 1). Tokens are always redacted.

dg_log() {
  local msg
  msg="$(date -u +%Y-%m-%dT%H:%M:%SZ) dringg[${DG_TAG:-gateway}] $*"
  if [ -w /proc/1/fd/1 ] && [ "$$" != 1 ]; then printf '%s\n' "$msg" >> /proc/1/fd/1; else printf '%s\n' "$msg" >&2; fi
}

# Show only the last 6 characters of a token: enough to tell tokens apart, useless to an attacker.
dg_redact() {
  local t=${1:-}
  if [ -z "$t" ] || [ "$t" = null ]; then printf '(none)'; else printf '...%s(%d chars)' "${t: -6}" "${#t}"; fi
}

dg_load_runtime() {
  # shellcheck disable=SC1091
  . /run/dringg/runtime.env
}

b64url() { base64 -w0 | tr '+/' '-_' | tr -d '='; }

hex_to_bin() { # stdin: hex string -> stdout: bytes
  local hex
  hex=$(tr -d ' \n')
  local i
  for ((i = 0; i < ${#hex}; i += 2)); do printf "\\x${hex:i:2}"; done
}

DG_STATE_FILE=/var/lib/dringg/device.json
