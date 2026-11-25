#!/bin/sh
# Local Linux build of the executable (cgo off, as the Go code of this app builds).
#
#   scripts/build-linux.sh [amd64|arm64]        default: the architecture of the host
#
# Output (build/out/): what mygo build writes for linux/<arch>: the executable, the
# <slug>-<version>-linux-<arch>.tar.gz with install.sh, and the deb, rpm and PKGBUILD
# of mygo.json linux.formats. All of them are unsigned local artifacts.
#
# NOT done here, and needed before this runs on Linux:
#   * libdringg.so: scripts/build-core.sh does not build it yet (PJSIP must be built with
#     -fPIC first, ADR 0016). internal/dgcore opens it next to the executable;
#   * the package metadata (mygo.json linux.depends) names no dependency yet, because the
#     real list (audio backend, OpenSSL, Opus, display stack)
#     is unknown until the core and the audio backend are built on a Linux machine.
# No PGP signing, no AppImage, no upload.
set -eu
. "$(dirname "$0")/lib.sh"
arch=${1:-}
if [ -z "$arch" ]; then case "$(uname -m)" in x86_64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) die "unknown host arch $(uname -m)" ;; esac; fi
case "$arch" in amd64|arm64) ;; *) die "usage: build-linux.sh [amd64|arm64]" ;; esac

say "mygo build linux/$arch (version $VERSION)"
mygo_build -platform "linux/$arch" -skip-notarize -o "$OUT_DIR"
ls -la "$OUT_DIR/linux-$arch" 2>/dev/null || ls -la "$OUT_DIR"
