#!/usr/bin/env bash
# Linux container check of the desktop workspace + the OS integrations (GPUI-006d). Runs INSIDE a throwaway container
# from `dringg-linux-build:ubuntu24.04` with the repository mounted read-only at /src and a private, writable /work:
#
#   docker run --rm --name dringg-gpui006d-check --cap-add NET_ADMIN \
#     -v "$PWD":/src:ro -v "$PWD/build/desktop/linux-d":/work -v "$PWD/build/desktop/linux-d/test-tmp":/src/build/desktop/test-tmp \
#     dringg-linux-build:ubuntu24.04 bash /src/apps/desktop/crates/dringg-app-platform/tests/linux_container.sh
#
# NET_ADMIN only inside the container's own network namespace (dummy interface up/down). Nothing outside /work is
# written. Steps print "=== <step>"; the script stops at the first failure.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
export CARGO_HOME=/work/cargo RUSTUP_HOME=/work/rustup CARGO_TARGET_DIR=/work/target
export PATH=/work/cargo/bin:$PATH
# Linking several GPUI debug binaries in parallel is OOM-killed in a 7-8 GB Docker VM: less debug info + 2 link jobs.
export CARGO_PROFILE_DEV_DEBUG=line-tables-only CARGO_BUILD_JOBS=2

echo "=== packages"
apt-get update -qq
apt-get install -y -qq --no-install-recommends rustup clang libclang-dev libxkbcommon-x11-dev libxkbcommon-dev libwayland-dev \
  libx11-xcb-dev libxcb1-dev libvulkan-dev libfontconfig-dev libzstd-dev dbus dbus-daemon python3 python3-dbus python3-gi \
  iproute2 ca-certificates >/dev/null
rustup toolchain install stable --profile minimal -c clippy >/dev/null 2>&1 || rustup default stable
rustup default stable >/dev/null
rustc --version

echo "=== core archive"
B=/work/core-build OUT=/work/core-lib
mkdir -p "$OUT"
cmake -S /src -B "$B" -G Ninja -DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF >/dev/null
cmake --build "$B" --target dringg_core >/dev/null
{ echo "CREATE $OUT/libDringgCore.a"; echo "ADDLIB $B/core/libdringg_core.a"
  for f in /src/third_party/install/linux-$(uname -m)/lib/lib*.a; do echo "ADDLIB $f"; done; echo SAVE; echo END; } | ar -M
export DRINGG_CORE_LIB_DIR=$OUT

cd /src/apps/desktop
echo "=== build (locked)"
time cargo build --locked --workspace --all-targets

echo "=== clippy (locked)"
cargo clippy --locked --workspace --all-targets -- -D warnings

echo "=== tests (locked, -j 1)"
free -m | head -2
cargo test --locked --workspace --no-fail-fast -j 1 2>&1 | tee /work/test.log | grep -E "^test result|FAILED|panicked" || true
! grep -q "FAILED\|panicked" /work/test.log

echo "=== XDG writers against temporary XDG folders"
T=$(mktemp -d)
XDG_CONFIG_HOME=$T/config XDG_DATA_HOME=$T/data cargo run --locked -q -p dringg-app-platform --example linux_smoke -- xdg

echo "=== network source: dummy interface up/down"
cargo build --locked -q -p dringg-app-platform --example linux_smoke
SMOKE=/work/target/debug/examples/linux_smoke
$SMOKE net
$SMOKE watch 14 > /work/watch.log &
WATCH=$!
sleep 4
if ip link add dummy0 type dummy 2>/dev/null; then
  ip addr add 10.99.0.1/24 dev dummy0 && ip link set dummy0 up
  sleep 4; $SMOKE net
  ip link set dummy0 down
  sleep 4; $SMOKE net
  ip link del dummy0
else
  echo "dummy interface NOT possible here (no NET_ADMIN)"
fi
wait $WATCH || true
cat /work/watch.log

echo "=== D-Bus: tray + notifications against fake services (dbus-run-session)"
LOG=$T/fake.log
dbus-run-session -- bash -c "
  python3 /src/apps/desktop/crates/dringg-app-platform/tests/fake_dbus_services.py $LOG &
  for i in \$(seq 50); do grep -q READY $LOG 2>/dev/null && break; sleep 0.1; done
  DRINGG_DBUS_FAKES=full DRINGG_FAKE_NOTIFY_LOG=$LOG cargo test --locked -q -p dringg-app-platform --test linux_dbus -- --nocapture --test-threads 1
"
echo '--- fake service log'; cat "$LOG"
echo "=== D-Bus: no watcher and no notification service"
dbus-run-session -- env DRINGG_DBUS_FAKES=no-watcher cargo test --locked -q -p dringg-app-platform --test linux_dbus -- --nocapture --test-threads 1

echo "=== real binary: single-instance forwarding + OS integration wiring (headless GPUI, fake session services)"
cargo build --locked -q -p dringg-app-ui --bin dringg-desktop
APPLOG=$T/app.log
mkdir -p "$T/run" && chmod 700 "$T/run"
dbus-run-session -- bash -c "
  python3 /src/apps/desktop/crates/dringg-app-platform/tests/fake_dbus_services.py $T/fake2.log &
  for i in \$(seq 50); do grep -q READY $T/fake2.log 2>/dev/null && break; sleep 0.1; done
  export DRINGG_APP_ID=org.dringg.phone.desktop.dev DRINGG_DATA_DIR=$T/appdata XDG_RUNTIME_DIR=$T/run XDG_CONFIG_HOME=$T/c2 XDG_DATA_HOME=$T/d2
  /work/target/debug/dringg-desktop --null-audio --exit-after 10 > $APPLOG 2>&1 &
  APP=\$!
  sleep 6
  /work/target/debug/dringg-desktop --null-audio 'tel:+1 555 0100'; echo second-launch-exit=\$?
  wait \$APP; echo first-launch-exit=\$?
"
echo '--- first instance log'; cat "$APPLOG"
echo '--- fake service log'; cat "$T/fake2.log"
ls -la "$T/run"
echo "=== ALL DONE"
