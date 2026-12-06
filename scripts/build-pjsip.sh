#!/usr/bin/env bash
# Builds the pinned PJSIP release for the host (macOS/Linux) into
# third_party/install/<triple>. Mobile/Windows builds have their own scripts.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
. "$ROOT/third_party/pjsip.version"
TRIPLE="$(uname -s | tr '[:upper:]' '[:lower:]')-$(uname -m)"
DEPS="${DRINGG_DEPS_DIR:-$ROOT/.deps}"   # download/extract cache; override to keep it private
SRC="$DEPS/pjproject-$PJSIP_VERSION"
PREFIX="$ROOT/third_party/install/$TRIPLE"
JOBS="$( (command -v nproc >/dev/null && nproc) || sysctl -n hw.ncpu)"
mkdir -p "$DEPS"
TARBALL="$DEPS/pjproject-$PJSIP_VERSION.tar.gz"
# macOS ships shasum; Linux ships sha256sum (shasum needs perl-modules).
if command -v sha256sum >/dev/null; then SHA256=(sha256sum); else SHA256=(shasum -a 256); fi
if [ ! -f "$TARBALL" ]; then
  curl -fsSL "$PJSIP_URL" -o "$TARBALL.part"
  mv "$TARBALL.part" "$TARBALL"
fi
if [ -f "$ROOT/third_party/pjsip.sha256" ]; then
  want="$(tr -d '[:space:]' < "$ROOT/third_party/pjsip.sha256")"
  if ! printf '%s  %s\n' "$want" "$TARBALL" | "${SHA256[@]}" -c -; then
    rm -f "$TARBALL"
    exit 1
  fi
else
  echo "WARNING: third_party/pjsip.sha256 missing; recording hash on first use" >&2
  "${SHA256[@]}" "$TARBALL" | cut -d' ' -f1 > "$ROOT/third_party/pjsip.sha256"
fi
rm -rf "$SRC"; tar -xzf "$TARBALL" -C "$DEPS"
cp "$ROOT/third_party/config_site.h" "$SRC/pjlib/include/pj/config_site.h"
cd "$SRC"
SSL_DIR="${OPENSSL_ROOT_DIR:-}"; OPUS_DIR="${OPUS_ROOT_DIR:-}"
if command -v brew >/dev/null; then
  : "${SSL_DIR:=$(brew --prefix openssl@3)}"; : "${OPUS_DIR:=$(brew --prefix opus)}"
elif [ "$(uname -s)" = Linux ]; then
  # Distro packages (libssl-dev, libopus-dev): headers in /usr/include, libs on
  # the default linker path (multiarch dirs included).
  : "${SSL_DIR:=/usr}"; : "${OPUS_DIR:=/usr}"
fi
ARGS=(--prefix="$PREFIX" --disable-video --disable-sdl --disable-ffmpeg --disable-v4l2 --disable-openh264 --disable-libyuv --disable-vpx)
[ -n "$SSL_DIR" ] && ARGS+=(--with-ssl="$SSL_DIR")
[ -n "$OPUS_DIR" ] && ARGS+=(--with-opus="$OPUS_DIR")
CFLAGS="-O2 -fPIC ${CFLAGS:-}" CXXFLAGS="-O2 -fPIC -std=c++17 ${CXXFLAGS:-}" ./configure "${ARGS[@]}"
make dep
make -j"$JOBS"
rm -rf "$PREFIX"; make install
echo "PJSIP $PJSIP_VERSION installed to $PREFIX"
