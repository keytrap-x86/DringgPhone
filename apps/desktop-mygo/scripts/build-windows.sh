#!/bin/sh
# Superseded by scripts/package-windows.sh (docs/packaging.md). Kept as a thin wrapper: one architecture (amd64 by
# default); the DLL comes from DRINGG_CORE_DLL (or DRINGG_CORE_DLL_<ARCH>).
exec "$(dirname "$0")/package-windows.sh" "${1:-amd64}"
