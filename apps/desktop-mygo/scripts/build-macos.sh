#!/bin/sh
# Superseded by scripts/package-macos.sh (docs/packaging.md): the library now goes into Contents/Frameworks and the
# bundle is "Dringg Phone Dev.app" in build/desktop-mygo/dist/macos-arm64. Kept as a thin wrapper.
exec "$(dirname "$0")/package-macos.sh" "$@"
