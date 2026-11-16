use std::{env, path::PathBuf, process::Command};

fn main() {
    println!("cargo:rerun-if-changed=native/macos.swift");
    println!("cargo:rerun-if-env-changed=MACOSX_DEPLOYMENT_TARGET");
    if env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("macos") {
        build_macos_bridge();
    }
    let full_static_crt = env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("windows")
        && env::var("CARGO_CFG_TARGET_FEATURE")
            .unwrap_or_default()
            .split(',')
            .any(|feature| feature == "crt-static");
    if full_static_crt {
        // Keep UCRT static too; Tauri's convenience helper deliberately selects a dynamic UCRT.
        let attributes = tauri_build::Attributes::new()
            .windows_attributes(tauri_build::WindowsAttributes::new().static_vc_runtime(false));
        tauri_build::try_build(attributes).expect("build the standalone Windows application");
    } else {
        tauri_build::build();
    }
}

fn build_macos_bridge() {
    let out = PathBuf::from(env::var_os("OUT_DIR").expect("Cargo OUT_DIR"));
    let arch = match env::var("CARGO_CFG_TARGET_ARCH").as_deref() {
        Ok("aarch64") => "arm64",
        Ok("x86_64") => "x86_64",
        other => panic!("unsupported macOS architecture: {other:?}"),
    };
    let deployment = env::var("MACOSX_DEPLOYMENT_TARGET").unwrap_or_else(|_| "14.0".into());
    let target = format!("{arch}-apple-macosx{deployment}");
    let sdk = Command::new("xcrun")
        .arg("--show-sdk-path")
        .output()
        .expect("find macOS SDK");
    assert!(sdk.status.success(), "xcrun could not find the macOS SDK");
    let sdk = String::from_utf8(sdk.stdout).expect("SDK path is UTF-8");
    let status = Command::new("xcrun")
        .args([
            "swiftc",
            "-emit-library",
            "-static",
            "-parse-as-library",
            "-swift-version",
            "6",
            "-strict-concurrency=complete",
            "-O",
            "-module-name",
            "DringgTauriMac",
            "-target",
            &target,
            "-sdk",
            sdk.trim(),
            "-module-cache-path",
        ])
        .arg(out.join("swift-module-cache"))
        .arg("native/macos.swift")
        .arg("-o")
        .arg(out.join("libDringgTauriMac.a"))
        .status()
        .expect("compile the native macOS bridge with swiftc");
    assert!(status.success(), "native macOS bridge did not compile");
    println!("cargo:rustc-link-search=native={}", out.display());
    println!("cargo:rustc-link-lib=static=DringgTauriMac");
    // Swift objects carry their autolink framework/runtime requirements. Supply the toolchain's
    // runtime search directory to clang, and use the OS's ABI-stable Swift runtime at execution.
    let info = Command::new("xcrun")
        .args(["swiftc", "-print-target-info", "-target", &target])
        .output()
        .expect("inspect Swift runtime paths");
    assert!(
        info.status.success(),
        "could not inspect Swift runtime paths"
    );
    // Runtime paths are emitted one per line in the toolchain's JSON. Avoid another build dependency.
    let info = String::from_utf8(info.stdout).expect("Swift target info is UTF-8");
    let mut in_paths = false;
    for line in info.lines() {
        if line.contains("\"runtimeLibraryPaths\"") {
            in_paths = true;
            continue;
        }
        if in_paths && line.contains(']') {
            break;
        }
        if in_paths {
            let path = line.trim().trim_end_matches(',').trim_matches('"');
            if !path.is_empty() {
                println!("cargo:rustc-link-search=native={path}");
            }
        }
    }
    println!("cargo:rustc-link-arg=-Wl,-rpath,/usr/lib/swift");
    for framework in [
        "AppKit",
        "CoreAudio",
        "Foundation",
        "Network",
        "UserNotifications",
    ] {
        println!("cargo:rustc-link-lib=framework={framework}");
    }
}
