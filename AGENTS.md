# DringgPhone engineering instructions

DringgPhone is a SIP softphone: one C++ SIP core (`core/`, PJSIP) and three applications on top of it: the desktop app in `apps/desktop-mygo` (Go/MyGo, macOS and Windows), the iOS app in `apps/ios` (with the shared Swift package `apps/apple-shared` and `bindings/swift`) and the Android app in `apps/android` (with `bindings/kotlin`). `infrastructure/` holds the SIP test server and the push gateways. Keep the repository lean: no new long-form status, progress or parity documents; durable facts go in the README or the `docs/` folder of the app they describe.

## Validation and handoff

Never mark a feature or operating system verified without executed evidence, and say what was not executed. No secrets in logs, snapshots, receipts or web storage. All blocking core calls run off the UI thread. Do not push, deploy, publish, or use distribution signing identities without explicit authorization. Local ad hoc development signing is part of the authorized build workflow.

GitHub Actions: only `.github/workflows/core.yml` (core build and tests, dev and asan presets, on standard `macos-latest` and
`ubuntu-24.04` runners). It costs nothing while the repository is public; the owner does not want paid runs (2026-12-02). Do not
add workflows, larger runners or release jobs, and remove the workflow before the repository is ever made private. Releases
are built on this Mac (see "Windows builds from the Mac").

## Apple artifact signing

Standing user instruction (2026-11-27): sign and notarize Apple release artifacts prepared for delivery in requested builds. For macOS, use the existing `Developer ID Application: Eugene BALL (5547MCNU8G)` identity and the existing `dringg-notary` keychain profile; the downloaded certificate is `~/Downloads/developerID_application.cer`. Use hardened runtime, secure timestamps, and only necessary entitlements; sign nested code first, staple the accepted ticket, and verify signatures, tickets, and Gatekeeper on the final extracted artifact. Keep private keys and notarization secrets in their existing stores and out of logs. This instruction authorizes signing and notarization for requested Apple builds; publishing, pushing, and deployment still need their own authorization. Local intermediate smoke packages may remain ad hoc, but delivered Apple releases must follow this instruction.

## Desktop app (Go/MyGo)

The desktop app is the native Go/MyGo application in `apps/desktop-mygo`. Read that app's `docs/conventions.md` and `docs/ui-spec.md` before changing it, and `docs/packaging.md` before touching a build, release or update script. Preserve the other applications and unrelated local edits. Use the installed MyGo source/API documentation and existing `kit`/tokens; no webview.

Run checks from that module through `./scripts/env.sh` or `make check`. Agents must use headless tests/PNG renders only: never launch the app, `mygo dev`, live SIP tests or deployed hosted services. Never access production application data or real credential stores. Development identity: `org.dringg.phone.mygo.dev`. Windows/Linux cross-compilation is not runtime verification. Recommendations remain proposals until accepted.

Native autopilot uses the pinned local module `apps/desktop-mygo/internal/nativeautomationbridge` and actual native windowHost memory tests (`autopilot_native_test.go`). Keep the nested module in build/vet/module/test/cross checks and in no-web source scanning. Do not patch the SDK cache, expose a general automation listener, store field values/Context in probes, bypass native widget handlers or weaken tracked-account ownership/cancellation. Real GUI/provider autopilot runs remain owner-operated.

## Windows builds from the Mac

Windows x64 packages are built from this Mac in the local UTM VM `winbuild-arm` (Windows Server 2025 ARM64; the x64 toolchain
runs under Windows' x64 emulation and the outputs are x64). The owner ran the 0.5.0 standalone release built this way on a real
Windows x64 PC on 2026-12-02. Use `~/bin/winbuild`: it starts the VM, waits for SSH (`ssh winbuild`), runs the command in
`C:\src\DringgPhone`, copies the artifacts back and, with `-s`, shuts the VM down. The script, the SSH entry and the VM belong to
this Mac, not to the repository; on another machine use a native Windows x64 PC as `docs/packaging.md` describes.

A desktop release means all three shipped targets unless the owner says otherwise. One command builds them from this Mac:

```bash
pnpm release:desktop            # darwin/arm64, darwin/amd64 and windows/amd64; name targets to build fewer
```

`scripts/release-desktop.sh` chains the macOS production workflow of `docs/packaging.md` for both architectures (core, Developer
ID signature, notarization, staple, signed update files) and, meanwhile, `pnpm release:desktop:mygo` in the VM. Everything lands
in `build/desktop-mygo/dist/production-<version>-<date>/` (Windows files in `windows-amd64/`). It refuses uncommitted tracked
changes, because the VM only builds commits, and it uploads nothing. Executed end to end on 2026-12-02 (0.5.0, commit `63ae117`,
folder `script-test-0.5.0-20261202`: both notary verdicts Accepted, Gatekeeper accepted, Windows checks passed).

For a single Windows build by hand: the VM has no GitHub credentials and builds commits only, never uncommitted edits. Send the
commit first:

```bash
git bundle create ~/VMs/winbuild/DringgPhone.bundle HEAD
scp -q ~/VMs/winbuild/DringgPhone.bundle winbuild:C:/winbuild/
~/bin/winbuild -d 'C:\src\DringgPhone' -- 'git fetch -q C:\winbuild\DringgPhone.bundle HEAD; git checkout -q --detach FETCH_HEAD; git log --oneline -1'
```

Dev package (no signing key):

```bash
~/bin/winbuild -s -d 'C:\src\DringgPhone' -a 'build\desktop-mygo\dist\dringgphone-dev-*-windows-amd64.zip' -o <folder> -- '$env:DRINGG_GO_ONLINE = "1"; pnpm build:desktop:mygo'
```

Standalone release, installer and update files (uses the update signing key stored in the VM; only when the owner asks for a
Windows release):

```bash
~/bin/winbuild -s -d 'C:\src\DringgPhone' -a 'build\desktop-mygo\dist\vm-release\*' -o <folder> -- '$env:DRINGG_UPDATE_KEY_FILE = "$env:APPDATA\mygo\update-keys\mygo-update.key"; $env:DRINGG_DIST_SUBDIR = "vm-release"; $env:DRINGG_GO_ONLINE = "1"; pnpm release:desktop:mygo'
```

A build in the VM is not runtime verification: nothing is launched there, and each release still needs the owner's run on a real
Windows x64 PC. Building publishes nothing; uploading a release needs its own authorization. Keep the signing key out of logs
and out of the copied artifacts.
