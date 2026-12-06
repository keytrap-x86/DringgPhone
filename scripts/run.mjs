#!/usr/bin/env node
// Cross-platform task runner behind the pnpm scripts in package.json (no dependencies).
// Usage: node scripts/run.mjs <task> [args...]   — `pnpm run` lists the tasks.
// Works on macOS, Linux and Windows. Tasks that only exist on some hosts say so instead of failing obscurely.
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, delimiter } from "node:path";
import { fileURLToPath } from "node:url";
import { stageBuild } from "./stage-releases.mjs";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
const [task, ...args] = process.argv.slice(2);
const isWin = process.platform === "win32";
const isMac = process.platform === "darwin";
const env = { ...process.env };

// Swift packages need full Xcode even when xcode-select points at the Command Line Tools.
const xcode = "/Applications/Xcode.app/Contents/Developer";
if (isMac && !env.DEVELOPER_DIR && existsSync(xcode)) env.DEVELOPER_DIR = xcode;

// With shell:true (Windows) Node joins the command line unquoted, so quote empty args and anything with spaces or shell metacharacters.
function quoteWinCmd(v) {
  const s = String(v);
  if (s === "") return '""';
  if (!/[\s"&|<>^%!]/.test(s)) return s;
  const escaped = s.replace(/(\\*)"/g, '$1$1\\"').replace(/(\\+)$/, "$1$1");
  return `"${escaped}"`.replace(/%/g, "^%");
}
const isBatchCmd = (cmd) => /\.(cmd|bat)$/i.test(cmd);
function run(cmd, cmdArgs = [], opts = {}) {
  const useShell = isWin && (isBatchCmd(cmd) || (!cmd.includes("\\") && !cmd.includes("/") && !cmd.endsWith(".exe") && !onPath(`${cmd}.exe`)));
  // Windows: one command line for cmd.exe when resolving .cmd/.bat shims (passing args separately with shell:true is DEP0190).
  const r = spawnSync(useShell ? [cmd, ...cmdArgs].map(quoteWinCmd).join(" ") : cmd, useShell ? [] : cmdArgs, {
    cwd: opts.cwd ? join(ROOT, opts.cwd) : ROOT,
    env: { ...env, ...(opts.env || {}) },
    stdio: "inherit",
    shell: useShell,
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
const windowsOnly = (what) => only(["win32"], what);

// ---- Windows: the MSVC environment -------------------------------------------------------------------
// CMake + Ninja and the PowerShell build scripts need Visual Studio's x64 developer environment. From a plain terminal it is imported once into `env`
// (this process and its children only; nothing on the machine changes): VsDevCmd.bat of the newest Visual
// Studio / Build Tools that has the x64 C++ toolset, located with vswhere. A Developer prompt (cl.exe already
// on PATH) is used as it is.
function onPath(exe) {
  const pathVar = Object.keys(env).find((k) => k.toUpperCase() === "PATH");
  return (env[pathVar] || "").split(delimiter).some((d) => d && existsSync(join(d, exe)));
}
let msvcReady = false;
function msvcEnv() {
  if (!isWin || msvcReady) return;
  msvcReady = true;
  if (onPath("cl.exe")) return;
  const vswhere = join(env["ProgramFiles(x86)"] || "C:\\Program Files (x86)", "Microsoft Visual Studio", "Installer", "vswhere.exe");
  if (!existsSync(vswhere)) {
    console.error("Visual Studio 2022 (or the Build Tools) with 'Desktop development with C++' is required: vswhere.exe not found");
    process.exit(2);
  }
  const vs = spawnSync(vswhere, ["-latest", "-products", "*", "-requires", "Microsoft.VisualStudio.Component.VC.Tools.x86.x64",
    "-property", "installationPath"], { encoding: "utf8" });
  const vsPath = (vs.stdout || "").split(/\r?\n/)[0].trim();
  const devCmd = join(vsPath, "Common7", "Tools", "VsDevCmd.bat");
  if (!vsPath || !existsSync(devCmd)) {
    console.error("no Visual Studio installation with the x64 C++ toolset (Microsoft.VisualStudio.Component.VC.Tools.x86.x64)");
    process.exit(2);
  }
  // cmd /s /c "<line>": the outer quotes are stripped and the line runs as written.
  const r = spawnSync(env.ComSpec || "cmd.exe", ["/d", "/s", "/c", `""${devCmd}" -arch=x64 -host_arch=x64 -no_logo >nul && set"`],
    { encoding: "utf8", env, windowsVerbatimArguments: true, maxBuffer: 16 * 1024 * 1024 });
  if (r.status !== 0) {
    console.error(`VsDevCmd.bat failed (exit ${r.status}): ${r.stderr || ""}`);
    process.exit(2);
  }
  // `set` prints the complete environment: it replaces ours (keys keep cmd's spelling, e.g. "Path", so no
  // second PATH entry can appear).
  for (const k of Object.keys(env)) delete env[k];
  for (const line of r.stdout.split(/\r?\n/)) {
    const i = line.indexOf("=");
    if (i > 0) env[line.slice(0, i)] = line.slice(i + 1);
  }
  console.log(`MSVC environment: ${devCmd}`);
}
// Runs one of the scripts/*.ps1 with Windows PowerShell 5.1 (present on every Windows 10/11).
const ps = (script, a = []) => run("powershell", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script, ...a]);
// --clean (the Unix scripts' spelling) -> -Clean.
const psArgs = (a) => a.map((x) => (x === "--clean" ? "-Clean" : x));
// ---- Android: Gradle wrapper, JDK, adb ----------------------------------------------------------------------------
// JAVA_HOME defaults to Android Studio's bundled JBR (the JDK Gradle/AGP are tested with) when it is not set.
function androidStudioJbr() {
  const home = env.HOME || env.USERPROFILE || "";
  const candidates = isMac
    ? ["/Applications/Android Studio.app/Contents/jbr/Contents/Home", join(home, "Applications/Android Studio.app/Contents/jbr/Contents/Home")]
    : isWin
      ? [join(env.ProgramFiles || "C:\\Program Files", "Android", "Android Studio", "jbr"), join(env.LOCALAPPDATA || "", "Programs", "Android Studio", "jbr")]
      : ["/opt/android-studio/jbr", join(home, "android-studio", "jbr"), "/snap/android-studio/current/jbr"];
  return candidates.find((d) => d && existsSync(join(d, "bin", isWin ? "java.exe" : "java")));
}
function androidSdk() {
  const home = env.HOME || env.USERPROFILE || "";
  return env.ANDROID_HOME || env.ANDROID_SDK_ROOT ||
    (isMac ? join(home, "Library", "Android", "sdk") : isWin ? join(env.LOCALAPPDATA || "", "Android", "Sdk") : join(home, "Android", "Sdk"));
}
const adbPath = () => join(androidSdk(), "platform-tools", isWin ? "adb.exe" : "adb");
const androidCoreLib = join(ROOT, "build", "android", "jniLibs", "arm64-v8a", "libdringg.so");
function gradle(gradleArgs) {
  if (!env.JAVA_HOME) {
    const jbr = androidStudioJbr();
    if (!jbr) {
      console.error("JAVA_HOME is not set and Android Studio's JBR was not found: set JAVA_HOME to a JDK 17+");
      process.exit(2);
    }
    env.JAVA_HOME = jbr;
  }
  const wrapper = isWin ? "gradlew.bat" : "./gradlew";
  run(wrapper, ["--offline", ...gradleArgs], { cwd: "apps/android" });
}
function needAndroidCore() {
  if (!existsSync(androidCoreLib)) {
    console.error(`the Android core library is missing (${androidCoreLib}): run 'pnpm build:core:android' first`);
    process.exit(2);
  }
}
function needAndroidDevice() {
  const r = spawnSync(adbPath(), ["get-state"], { encoding: "utf8" });
  if (r.error || r.status !== 0 || !String(r.stdout).includes("device")) {
    console.error("no running Android device/emulator (adb get-state failed): start one, e.g. scripts/android-emulator.sh start");
    process.exit(2);
  }
}

const self = (t, a = []) => run(process.execPath, [fileURLToPath(import.meta.url), t, ...a]);

const tasks = {
  // ---- third-party dependencies ----
  deps() {
    if (isWin) return self("build:deps:windows", args);
    sh("scripts/build-pjsip.sh", args);
  },
  // OpenSSL, Opus, SQLite and PJSIP for MSVC x64 (/MD) into third_party/install/windows-x64; flag: --clean.
  "build:deps:windows"() {
    windowsOnly("builds the pinned dependencies with MSVC; on macOS see build:deps:apple, on Linux deps");
    msvcEnv();
    ps("scripts/build-deps-windows.ps1", psArgs(args));
  },

  // ---- shared core (C++) ----
  "build:core"() {
    // Windows: the windows-dev preset (MSVC, tests); the dependencies must be built (build:deps:windows).
    const preset = isWin ? "windows-dev" : "dev";
    msvcEnv();
    run("cmake", ["--preset", preset]);
    run("cmake", ["--build", "--preset", preset]);
  },
  "test:core"() {
    if (isWin) {
      // Unit tests only: SIPp, live server and POSIX-harness tests skip with their reason (the live ones are
      // excluded, as test-core.sh does without a reachable server).
      self("build:core");
      msvcEnv();
      return run("ctest", ["--preset", "windows-dev", "-j8", "-E", "live", ...args]);
    }
    sh("scripts/test-core.sh", args.length ? args : ["dev"]);
  },
  "test:core:all"() { unixOnly("uses scripts/test-core.sh"); sh("scripts/test-core.sh", ["dev", "asan", "tsan"]); },
  "test:integration"() {
    unixOnly("needs the Docker SIP test server and tests/integration/run.sh");
    run("cmake", ["-S", ".", "-B", "build/cli", "-G", "Ninja", "-DCMAKE_BUILD_TYPE=Debug"]);
    run("cmake", ["--build", "build/cli"]);
    sh("tests/integration/run.sh", args);
  },
  "test:linux"() { unixOnly("runs the Linux build in Docker via scripts/linux-container-build.sh"); sh("scripts/linux-container-build.sh", args); },

  // ---- core packaged for the Apple apps ----
  // OpenSSL + Opus (pinned sources, static) and PJSIP for macOS 14 / iOS 16 device / iOS simulator; flags: --clean, slice names.
  "build:deps:apple"() {
    macOnly("builds the pinned OpenSSL, Opus and PJSIP for the macOS and iOS slices with Xcode.");
    sh("scripts/build-deps-apple.sh", args);
    sh("scripts/build-pjsip-apple.sh", args);
  },
  "build:core:apps"() {
    macOnly("packages the core as an xcframework (macOS, iOS device, iOS simulator) with Xcode.");
    // builds the three slices and their pinned dependencies (build:deps:apple runs implicitly; idempotent)
    sh("scripts/build-core-apple.sh", args);
  },

  // ---- core for Android (NDK; docs/build/android.md) ----
  // The pinned NDK into the Android SDK (+ the headless test AVD); flags: --accept-android-sdk-license, --avd.
  "deps:android"() { macOnly("the NDK pin is the macOS archive (see docs/build/android.md)"); sh("scripts/android-toolchain.sh", args); },
  // OpenSSL, Opus, SQLite and PJSIP for Android into third_party/install/android-<abi>; flags: --clean, ABI names.
  "build:deps:android"() {
    unixOnly("the Android dependency scripts are bash");
    sh("scripts/build-deps-android.sh", args);
    sh("scripts/build-pjsip-android.sh", args);
  },
  // libdringg.so + merged static archive under build/android/; flags: --tests, ABI names.
  "build:core:android"() { unixOnly("the Android core script is bash"); sh("scripts/build-core-android.sh", args); },
  // The doctest suite on the emulator/device via adb (needs build:core:android --tests); flags: --live, --keep-emulator.
  "test:core:android"() { unixOnly("the Android test script is bash"); sh("scripts/test-core-android.sh", args); },

  // ---- Android app (Gradle in apps/android; apps/android/README.md) ----
  // Extra arguments go to Gradle (e.g. -Pdringg.coreInclude=build/android/include-head, -Pdringg.nullAudio=true).
  // Debug app on the native core, installed and started on the running device/emulator.
  "dev:android"() {
    needAndroidCore();
    needAndroidDevice();
    gradle([":app:installDebug", "-Pdringg.native=true", ...args]);
    run(adbPath(), ["shell", "am", "start", "-n", "org.dringg.phone.dev/org.dringg.phone.MainActivity"]);
  },
  // Debug APK (native core when it is built, else the JVM-only build) + lint.
  "build:android"() {
    const native = existsSync(androidCoreLib) ? ["-Pdringg.native=true"] : [];
    if (!native.length) console.log(`note: ${androidCoreLib} missing, building without the native core ('pnpm build:core:android' first)`);
    gradle([":app:assembleDebug", ":app:lintDebug", ":dringg:lintDebug", ...native, ...args]);
  },
  // Signed release APK (apps/android/app/build/outputs/apk/release/app-release.apk). Signing comes from the
  // git-ignored apps/android/keystore.properties; without it the APK is unsigned and cannot be installed.
  "release:android"() {
    needAndroidCore();
    gradle([":app:assembleRelease", ":app:lintRelease", "-Pdringg.native=true", ...args]);
    stageBuild("android", args, env);
  },
  // JVM unit tests (no device, no native library).
  "test:android"() { gradle([":core-logic:test", ":dringg:testDebugUnitTest", ":app:testDebugUnitTest", ...args]); },
  // Instrumented tests (binding + app) with the native core on the running emulator/device. Live tests run when
  // DRINGG_IT_PASSWORD_1002 is set: server DRINGG_IT_ANDROID_SERVER (default 10.0.2.2); DRINGG_IT_MEDIA=1 when the
  // server advertises an emulator-reachable address (calls); DRINGG_IT_TLS_SERVER (+ DRINGG_IT_TLS_MISMATCH_SERVER) and
  // DRINGG_IT_TLS_CA (path of the test CA PEM) for the TLS tests. Without them those tests are reported as skipped.
  "test:android:device"() {
    needAndroidCore();
    needAndroidDevice();
    const live = [];
    const ia = (k, v) => live.push(`-Pandroid.testInstrumentationRunnerArguments.${k}=${v}`);
    if (env.DRINGG_IT_PASSWORD_1002) {
      ia("dringgServer", env.DRINGG_IT_ANDROID_SERVER || "10.0.2.2");
      ia("dringgPassword1002", env.DRINGG_IT_PASSWORD_1002);
      if (env.DRINGG_IT_MEDIA === "1") ia("dringgMedia", "true");
      if (env.DRINGG_IT_TLS_SERVER) ia("dringgTlsServer", env.DRINGG_IT_TLS_SERVER);
      if (env.DRINGG_IT_TLS_MISMATCH_SERVER) ia("dringgTlsMismatchServer", env.DRINGG_IT_TLS_MISMATCH_SERVER);
      if (env.DRINGG_IT_TLS_CA) ia("dringgTlsCa", readFileSync(env.DRINGG_IT_TLS_CA).toString("base64"));
    }
    // --continue: both modules' suites run even when the first one has a failure.
    gradle([":dringg:connectedDebugAndroidTest", ":app:connectedDebugAndroidTest", "--continue", "-Pdringg.native=true", ...live, ...args]);
  },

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
  // The shared Swift logic (apps/apple-shared) on macOS.
  "test:apple-shared"() {
    macOnly("needs Xcode's Swift toolchain");
    run("swift", ["test", ...args], { cwd: "apps/apple-shared" });
  },

  // ---- native Go/MyGo desktop (separate app and shared SIP library) ----
  // Every shipped desktop target from this Mac: macOS arm64 and Intel (signed, notarized, with update files) and
  // Windows x64 (built in the local Windows VM). Nothing is uploaded.
  "release:desktop"() {
    const targets = args[0] === "--" ? args.slice(1) : args;
    if (targets.includes("--help")) { console.log("usage: pnpm release:desktop [darwin/arm64] [darwin/amd64] [windows/amd64]"); return; }
    macOnly("chains the macOS release workflow and the Windows VM build; on a Windows PC use release:desktop:mygo");
    sh("scripts/release-desktop.sh", targets);
  },

  "release:desktop:mygo"() {
    const releaseArgs = args[0] === "--" ? args.slice(1) : args;
    const usage = "usage: pnpm release:desktop:mygo [--platform windows/amd64]";
    if (releaseArgs.includes("--help")) { console.log(usage); return; }
    if (releaseArgs.length && !(releaseArgs.length === 2 && releaseArgs[0] === "--platform" && releaseArgs[1] === "windows/amd64") &&
        !(releaseArgs.length === 1 && releaseArgs[0] === "--platform=windows/amd64")) {
      console.error(usage); process.exit(2);
    }
    windowsOnly("the fully static MyGo release currently builds natively on Windows x64");
    ps("apps/desktop-mygo/scripts/release-windows.ps1");
    stageBuild("desktop-mygo-release", ["--platform", "windows/amd64"], env);
  },

  "build:desktop:mygo"() {
    const buildArgs = args[0] === "--" ? args.slice(1) : args;
    const usage = "usage: pnpm build:desktop:mygo [--platform windows/amd64|windows/arm64|darwin/amd64|darwin/arm64|linux/amd64|linux/arm64]";
    if (buildArgs.includes("--help")) { console.log(usage); return; }
    let platform = `${isWin ? "windows" : process.platform}/${process.arch === "x64" ? "amd64" : process.arch}`;
    if (buildArgs.length === 2 && buildArgs[0] === "--platform") platform = buildArgs[1];
    else if (buildArgs.length === 1 && buildArgs[0].startsWith("--platform=")) platform = buildArgs[0].slice("--platform=".length);
    else if (buildArgs.length) { console.error(usage); process.exit(2); }
    if (!/^(windows|darwin|linux)\/(amd64|arm64)$/.test(platform)) { console.error(usage); process.exit(2); }
    const [os, arch] = platform.split("/");
    if ((isWin && platform !== "windows/amd64") || (os === "darwin" && !isMac)) {
      console.error("Native Windows builds support windows/amd64; macOS packages require a Mac. Other cross-builds use the existing MyGo scripts on macOS/Linux.");
      process.exit(2);
    }
    if (isWin) ps("apps/desktop-mygo/scripts/build-windows.ps1");
    else {
      const cwd = "apps/desktop-mygo";
      sh("scripts/env.sh", ["go", "-C", "internal/nativeautomationbridge", "build", "./..."], { cwd });
      const script = os === "darwin" ? "release-macos.sh" : `package-${os}.sh`;
      sh(`scripts/${script}`, [arch], { cwd });
    }
    stageBuild("desktop-mygo", ["--platform", platform], env);
  },

  // ---- SIP test server (Docker) ----
  "server:up"() { unixOnly("the test server scripts are bash; on Windows run it under WSL or on another machine"); sh("infrastructure/sip-test-server/up.sh"); },
  "server:down"() { unixOnly("the test server scripts are bash"); sh("infrastructure/sip-test-server/down.sh"); },

  // ---- everything this host can do ----
  build() {
    self("build:core");
    if (isMac) self("build:core:apps");
  },
  test() {
    self("test:core");
    if (isMac) self("test:apple-shared");
  },
};

if (!task || !tasks[task]) {
  console.error((task ? `unknown task '${task}'.\n` : "") + "tasks:\n  " + Object.keys(tasks).join("\n  "));
  process.exit(2);
}
tasks[task]();
