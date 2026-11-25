#!/bin/sh
# Source this file (". scripts/env.sh") or run a command through it
# ("scripts/env.sh go test ./..."). Sets what every go / mygo call of this module needs.
#
# - GOTOOLCHAIN: MyGo needs Go >= 1.27.3.
# - TMPDIR/TMP/TEMP: test files stay in .local/test-tmp (git-ignored, inside this module).
# - DRINGG_CORE_LIB: the desktop shared library built by scripts/build-core.sh. Tests that
#   need it skip when it is absent, UNLESS DRINGG_REQUIRE_CORE=1 (make test / make check set it):
#   then a missing or unloadable library fails the test.
# - Builds use the default -mod=readonly: go.mod/go.sum are never rewritten by go build/test.
# - Offline by default (GOPROXY=off, modules come from the module cache; go.sum is committed).
#   Set DRINGG_GO_ONLINE=1 to let go reach the module proxy.
APP_DIR=$(cd "$(dirname "${BASH_SOURCE:-$0}")/.." && pwd)
REPO_DIR=$(cd "$APP_DIR/../.." && pwd)

export GOTOOLCHAIN="${GOTOOLCHAIN_DRINGG:-go1.27.4}"
mkdir -p "$APP_DIR/.local/test-tmp"
export TMPDIR="$APP_DIR/.local/test-tmp" TMP="$APP_DIR/.local/test-tmp" TEMP="$APP_DIR/.local/test-tmp"

case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) CORE_DIR="$REPO_DIR/build/desktop-mygo/core-macos-aarch64"; CORE_FILE=libdringg.dylib ;;
  Linux-x86_64) CORE_DIR="$REPO_DIR/build/desktop-mygo/core-linux-x86_64"; CORE_FILE=libdringg.so ;;
  Linux-aarch64) CORE_DIR="$REPO_DIR/build/desktop-mygo/core-linux-aarch64"; CORE_FILE=libdringg.so ;;
  *) CORE_DIR=""; CORE_FILE="" ;;
esac
if [ -z "${DRINGG_CORE_LIB:-}" ] && [ -n "$CORE_DIR" ]; then
  export DRINGG_CORE_LIB="$CORE_DIR/$CORE_FILE"
fi
if [ -z "${DRINGG_GO_ONLINE:-}" ]; then export GOPROXY=off; fi

if [ "$#" -gt 0 ]; then
  cd "$APP_DIR" && exec "$@"
fi
