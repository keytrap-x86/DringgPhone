use std::{env, fs, path::PathBuf, process::Command};

fn main() {
    println!("cargo:rerun-if-changed=build.rs");
    println!("cargo:rerun-if-env-changed=RC");
    if env::var("CARGO_CFG_TARGET_OS").as_deref() != Ok("windows") {
        return;
    }
    assert_eq!(
        env::var("CARGO_CFG_TARGET_ENV").as_deref(),
        Ok("msvc"),
        "the Windows desktop app requires the MSVC toolchain"
    );

    let manifest =
        PathBuf::from(env::var_os("CARGO_MANIFEST_DIR").expect("Cargo manifest directory"));
    let icon = manifest.join("../../../../assets/icons/app-icon.ico");
    println!("cargo:rerun-if-changed={}", icon.display());
    let out = PathBuf::from(env::var_os("OUT_DIR").expect("Cargo output directory"));

    // GPUI's Windows backend loads icon resource 1 for every app window. The same
    // resource supplies Explorer, shortcuts and the taskbar with the application icon.
    // Copy beside the RC input so paths containing spaces or non-ASCII characters
    // never need escaping inside the resource script.
    fs::copy(icon, out.join("app-icon.ico")).expect("copy the Windows application icon");
    fs::write(out.join("app-icon.rc"), "1 ICON \"app-icon.ico\"\n")
        .expect("write the Windows icon resource");
    let status = Command::new(env::var_os("RC").unwrap_or_else(|| "rc.exe".into()))
        .current_dir(&out)
        .args(["/nologo", "/fo", "app-icon.res", "app-icon.rc"])
        .status()
        .expect("Windows SDK resource compiler missing; use pnpm build:desktop or a Visual Studio developer terminal (RC can override rc.exe)");
    assert!(
        status.success(),
        "Windows icon resource compilation failed: {status}"
    );
    println!(
        "cargo:rustc-link-arg-bin=dringg-desktop={}",
        out.join("app-icon.res").display()
    );
}
