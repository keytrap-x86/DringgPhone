#!/usr/bin/env bash
# Builds and tests the native core on Linux (ubuntu:24.04) inside Docker,
# including LeakSanitizer (part of the `asan` preset; unavailable on macOS arm64).
#
# Usage: scripts/linux-container-build.sh [preset ...]     (default: dev asan)
#
# Isolation: the repo is bind-mounted at /src and shared with the host, but
#  - /src/build is a named Docker volume, so Linux binaries never land in the
#    host's build/<preset> (presets keep their binaryDir, no cmake -B tricks);
#  - /src/.deps is a named volume, so the container never deletes/replaces the
#    host's extracted PJSIP source tree;
#  - third_party/install/linux-<arch> is written on the shared mount (git-ignored,
#    distinct from darwin-*) and reused on later runs if libpjproject.pc exists.
# Reset caches with: docker volume rm dringg-linux-build dringg-linux-deps
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
IMAGE=dringg-linux-build:ubuntu24.04
PRESETS=("$@"); [ ${#PRESETS[@]} -gt 0 ] || PRESETS=(dev asan)
START=$SECONDS

docker build -t "$IMAGE" "$ROOT/infrastructure/linux-build"

# Never leak the live-server gate into the container.
# SYS_PTRACE: LeakSanitizer stops the process via ptrace; without it LSan aborts
# in containers. detect_leaks defaults to 1 on Linux (the asan test preset's
# ASAN_OPTIONS does not disable it).
rc=0
docker run --rm -i --cap-add=SYS_PTRACE \
  -v "$ROOT":/src \
  -v dringg-linux-build:/src/build \
  -v dringg-linux-deps:/src/.deps \
  -e DRINGG_DEPS_DIR=/src/.deps \
  -e "PRESETS=${PRESETS[*]}" \
  "$IMAGE" bash -s <<'INNER' || rc=$?
set -uo pipefail
cd /src
TRIPLE="linux-$(uname -m)"
declare -a SUMMARY; FAIL=0
step() { # step <label> <cmd...>
  local label=$1; shift
  echo; echo "=== $label"
  if "$@"; then SUMMARY+=("PASS  $label"); else SUMMARY+=("FAIL  $label"); FAIL=1; return 1; fi
}
if [ -f "third_party/install/$TRIPLE/lib/pkgconfig/libpjproject.pc" ]; then
  echo "=== PJSIP: reusing third_party/install/$TRIPLE"; SUMMARY+=("PASS  pjsip (reused)")
else
  step "pjsip build ($TRIPLE)" scripts/build-pjsip.sh || { printf '%s\n' "${SUMMARY[@]}"; exit 1; }
fi
for p in $PRESETS; do
  step "$p: configure" cmake --preset "$p" || continue
  step "$p: build"     cmake --build --preset "$p" || continue
  step "$p: ctest"     ctest --preset "$p" -j4 --output-on-failure
done
echo; echo "=========== SUMMARY ($TRIPLE) ==========="
printf '%s\n' "${SUMMARY[@]}"
exit $FAIL
INNER
echo "Total wall time: $((SECONDS-START))s; exit code $rc"
exit $rc
