#!/usr/bin/env node
// Cross-platform task runner behind the pnpm scripts in package.json (no dependencies).
// Usage: node scripts/run.mjs <task> [args...]   — `pnpm run` lists the tasks.
// Works on macOS, Linux and Windows. Tasks that only exist on some hosts say so instead of failing obscurely.
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, copyFileSync } from "node:fs";
import { dirname, join, delimiter } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
const [task, ...args] = process.argv.slice(2);
const isWin = process.platform === "win32";
const isMac = process.platform === "darwin";
const env = { ...process.env };

// Homebrew's rustup is keg-only on macOS: add it when present.
const brewRustup = "/opt/homebrew/opt/rustup/bin";
if (isMac && existsSync(brewRustup)) env.PATH = brewRustup + delimiter + env.PATH;
// Swift packages need full Xcode even when xcode-select points at the Command Line Tools.
const xcode = "/Applications/Xcode.app/Contents/Developer";
if (isMac && !env.DEVELOPER_DIR && existsSync(xcode)) env.DEVELOPER_DIR = xcode;

// With shell:true (Windows) Node joins the command line unquoted, so quote anything containing spaces.
const q = (v) => (isWin && /\s/.test(v) && !/^".*"$/.test(v) ? `"${v}"` : v);
function run(cmd, cmdArgs = [], opts = {}) {
  const r = spawnSync(q(cmd), cmdArgs.map(q), {
    cwd: opts.cwd ? join(ROOT, opts.cwd) : ROOT,
    env: { ...env, ...(opts.env || {}) },
    stdio: "inherit",
    shell: isWin, // lets Windows resolve cargo.exe / cmake.exe / .cmd shims from PATH
  });
  if (r.error) {
    console.error(`could not start '${cmd}': ${r.error.message}`);
    process.exit(127);
  }
  if (r.status !== 0) process.exit(r.status ?? 1);
}
function only(hosts, what) {
  if (!hosts.includes(process.platform)) {
    console.error(`'${task}' is not available on ${process.platform}: ${what}`);
    process.exit(2);
  }
}
const unixOnly = (what) => only(["darwin", "linux"], what);
const macOnly = (what) => only(["darwin"], what);
const sh = (script, a = [], opts) => run("bash", [script, ...a], opts);
const self = (t, a = []) => run(process.execPath, [fileURLToPath(import.meta.url), t, ...a]);
const desktopBin = join(ROOT, "build", "desktop", "release", isWin ? "dringg-desktop.exe" : "dringg-desktop");

const tasks = {
  // ---- third-party dependencies ----
  deps() {
    unixOnly("PJSIP is built by scripts/build-pjsip.sh. A Windows (MSVC) build of PJSIP, OpenSSL and Opus is not scripted yet; see apps/desktop/WINDOWS-CHECKLIST.md.");
    sh("scripts/build-pjsip.sh", args);
  },

  // ---- shared core (C++) ----
  "build:core"() {
    unixOnly("the CMake presets assume the Unix PJSIP install; the MSVC core build is described in apps/desktop/WINDOWS-CHECKLIST.md and bindings/rust/README.md (unverified).");
    run("cmake", ["--preset", "dev"]);
    run("cmake", ["--build", "--preset", "dev"]);
  },
  "test:core"() { unixOnly("uses scripts/test-core.sh"); sh("scripts/test-core.sh", args.length ? args : ["dev"]); },
  "test:core:all"() { unixOnly("uses scripts/test-core.sh"); sh("scripts/test-core.sh", ["dev", "asan", "tsan"]); },
  "test:integration"() {
    unixOnly("needs the Docker SIP test server and tests/integration/run.sh");
    run("cmake", ["-S", ".", "-B", "build/cli", "-G", "Ninja", "-DCMAKE_BUILD_TYPE=Debug"]);
    run("cmake", ["--build", "build/cli"]);
    sh("tests/integration/run.sh", args);
  },
  "test:linux"() { unixOnly("runs the Linux build in Docker via scripts/linux-container-build.sh"); sh("scripts/linux-container-build.sh", args); },

  // ---- core packaged for the Apple and Rust apps ----
  // OpenSSL + Opus (pinned sources, static) and PJSIP for macOS 14 / iOS 16 device / iOS simulator; flags: --clean, slice names.
  "build:deps:apple"() {
    macOnly("builds the pinned OpenSSL, Opus and PJSIP for the macOS and iOS slices with Xcode.");
    sh("scripts/build-deps-apple.sh", args);
    sh("scripts/build-pjsip-apple.sh", args);
  },
  "build:core:apps"() {
    macOnly("packages the core as an xcframework (macOS, iOS device, iOS simulator) and as the static library the Rust apps link. On Linux follow apps/desktop/README.md; on Windows apps/desktop/WINDOWS-CHECKLIST.md.");
    // builds the three slices and their pinned dependencies (build:deps:apple runs implicitly; idempotent)
    sh("scripts/build-core-apple.sh", args);
    for (const d of ["build/desktop/core-macos-aarch64", "build/rust-binding/core-macos-aarch64"]) {
      mkdirSync(join(ROOT, d), { recursive: true });
      copyFileSync(join(ROOT, "build/apple/stage-macos-arm64/libDringgCore.a"), join(ROOT, d, "libDringgCore.a"));
    }
    console.log("core library refreshed for the macOS app (xcframework) and the desktop app");
  },

  // ---- macOS app (Swift) ----
  "build:macos"() { macOnly("the SwiftUI app builds on macOS only"); sh("apps/macos/Scripts/bundle.sh", args); },
  "dev:macos"() {
    macOnly("the SwiftUI app builds on macOS only");
    // development copy: its own bundle id and data, ad-hoc signed; never touches the real app
    const out = join(ROOT, "build", "macos-app-dev");
    sh("apps/macos/Scripts/bundle.sh", [out], { env: { DRINGG_SIGN_IDENTITY: "-", DRINGG_BUNDLE_ID: "org.dringg.phone.dev" } });
    run("open", ["-n", join(out, "DringgPhone.app")]);
  },
  "open:macos"() { macOnly("the SwiftUI app runs on macOS only"); run("open", [join(ROOT, "build/macos-app/DringgPhone.app")]); },
  // DringgKit's XCTest suite on the iOS simulator (set DRINGG_IT_PASSWORD_1002 and optionally DRINGG_IT_SERVER for the live tests).
  "test:swift:ios"() {
    macOnly("needs Xcode and the iOS simulator");
    const dest = env.DRINGG_IOS_DESTINATION || "platform=iOS Simulator,name=iPhone 17 Pro,OS=26.5";
    const live = {};
    if (env.DRINGG_IT_PASSWORD_1002) {
      live.TEST_RUNNER_DRINGG_IT_PASSWORD_1002 = env.DRINGG_IT_PASSWORD_1002;
      live.TEST_RUNNER_DRINGG_IT_SERVER = env.DRINGG_IT_SERVER || "127.0.0.1";
    }
    run("xcodebuild", ["test", "-scheme", "DringgKit", "-destination", dest, ...args], { cwd: "bindings/swift", env: live });
  },
  "test:macos"() {
    macOnly("the SwiftUI app builds on macOS only");
    // The shared logic (apps/apple-shared) and the macOS app both; `run` exits on the first failure.
    run("swift", ["test", ...args], { cwd: "apps/apple-shared" });
    run("swift", ["test", ...args], { cwd: "apps/macos" });
  },

  // ---- desktop app (Rust + GPUI): Windows and Linux; also runs on macOS for development ----
  // These need the core static library first (DRINGG_CORE_LIB_DIR; see apps/desktop/README.md).
  "dev:desktop"() { run("cargo", ["run", "-p", "dringg-app-ui", "--bin", "dringg-desktop", "--", ...args], { cwd: "apps/desktop" }); },
  "build:desktop"() { run("cargo", ["build", "--release", ...args], { cwd: "apps/desktop" }); },
  "start:desktop"() {
    if (!existsSync(desktopBin)) { console.error("not built yet: run 'pnpm build:desktop' first"); process.exit(2); }
    run(desktopBin, args);
  },
  "test:desktop"() {
    run("cargo", ["test", "--workspace", ...args], { cwd: "apps/desktop" });
    run("cargo", ["clippy", "--workspace", "--all-targets", "--", "-D", "warnings"], { cwd: "apps/desktop" });
  },
  "test:rust"() { run("cargo", ["test", ...args], { cwd: "bindings/rust" }); },

  // ---- SIP test server (Docker) ----
  "server:up"() { unixOnly("the test server scripts are bash; on Windows run it under WSL or on another machine"); sh("infrastructure/sip-test-server/up.sh"); },
  "server:down"() { unixOnly("the test server scripts are bash"); sh("infrastructure/sip-test-server/down.sh"); },

  // ---- everything this host can do ----
  build() {
    if (isMac) { self("build:core"); self("build:core:apps"); self("build:macos"); }
    else if (!isWin) self("build:core");
    self("build:desktop");
  },
  test() {
    if (!isWin) self("test:core");
    if (isMac) self("test:macos");
    self("test:desktop");
  },
};

if (!task || !tasks[task]) {
  console.error((task ? `unknown task '${task}'.\n` : "") + "tasks:\n  " + Object.keys(tasks).join("\n  "));
  process.exit(2);
}
tasks[task]();
