#!/bin/sh
# Superseded by scripts/package-linux.sh (docs/packaging.md). Kept as a thin wrapper: one architecture (the host's by
# default); the library comes from DRINGG_CORE_SO (or DRINGG_CORE_SO_<ARCH>).
arch=${1:-}
if [ -z "$arch" ]; then case "$(uname -m)" in x86_64) arch=amd64 ;; *) arch=arm64 ;; esac; fi
exec "$(dirname "$0")/package-linux.sh" "$arch"
