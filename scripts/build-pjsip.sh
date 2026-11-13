#!/usr/bin/env bash
# Builds the pinned PJSIP release for the host (macOS/Linux) into
# third_party/install/<triple>. Mobile/Windows builds have their own scripts.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
. "$ROOT/third_party/pjsip.version"
TRIPLE="$(uname -s | tr '[:upper:]' '[:lower:]')-$(uname -m)"
SRC="$ROOT/.deps/pjproject-$PJSIP_VERSION"
PREFIX="$ROOT/third_party/install/$TRIPLE"
JOBS="$( (command -v nproc >/dev/null && nproc) || sysctl -n hw.ncpu)"
mkdir -p "$ROOT/.deps"
TARBALL="$ROOT/.deps/pjproject-$PJSIP_VERSION.tar.gz"
[ -f "$TARBALL" ] || curl -fsSL "$PJSIP_URL" -o "$TARBALL"
if [ -f "$ROOT/third_party/pjsip.sha256" ]; then
  echo "$(cat "$ROOT/third_party/pjsip.sha256")  $TARBALL" | shasum -a 256 -c -
else
  echo "WARNING: third_party/pjsip.sha256 missing; recording hash on first use" >&2
  shasum -a 256 "$TARBALL" | cut -d' ' -f1 > "$ROOT/third_party/pjsip.sha256"
fi
rm -rf "$SRC"; tar -xzf "$TARBALL" -C "$ROOT/.deps"
cp "$ROOT/third_party/config_site.h" "$SRC/pjlib/include/pj/config_site.h"
cd "$SRC"
SSL_DIR="${OPENSSL_ROOT_DIR:-}"; OPUS_DIR="${OPUS_ROOT_DIR:-}"
if command -v brew >/dev/null; then
  : "${SSL_DIR:=$(brew --prefix openssl@3)}"; : "${OPUS_DIR:=$(brew --prefix opus)}"
fi
ARGS=(--prefix="$PREFIX" --disable-video --disable-sdl --disable-ffmpeg --disable-v4l2 --disable-openh264 --disable-libyuv --disable-vpx)
[ -n "$SSL_DIR" ] && ARGS+=(--with-ssl="$SSL_DIR")
[ -n "$OPUS_DIR" ] && ARGS+=(--with-opus="$OPUS_DIR")
CFLAGS="-O2 -fPIC ${CFLAGS:-}" CXXFLAGS="-O2 -fPIC -std=c++17 ${CXXFLAGS:-}" ./configure "${ARGS[@]}"
make dep
make -j"$JOBS"
rm -rf "$PREFIX"; make install
echo "PJSIP $PJSIP_VERSION installed to $PREFIX"
