//! Links the static DringgCore archive and checks the hand-written struct
//! layouts against the C compiler.
//!
//! Library lookup (first hit wins):
//!   1. `DRINGG_CORE_LIB_DIR`: a directory holding `libDringgCore.a` (one
//!      archive: dringg_core + PJSIP; see bindings/rust/README.md).
//!   2. `<repo>/build/rust-spike/core-<os>-<arch>/`.
//! System libraries the archive needs are added per target OS (below);
//! `DRINGG_CORE_EXTRA_LIBS` (space-separated `-l` names) appends more.
//! `DRINGG_SYS_NO_LINK=1` emits no link directives (compile-only checks).
//!
//! Layout: when building for the host, a tiny C program prints sizeof/offsetof
//! of every mirrored struct from the real header (`core/include`, or
//! `DRINGG_CORE_INCLUDE_DIR`); the values are written to `$OUT_DIR/c_layout.rs`
//! and compared with the Rust structs by the crate's tests. No bindgen and no
//! libclang are involved.
use std::{env, fs, path::PathBuf, process::Command};

fn main() {
    let manifest = PathBuf::from(env::var("CARGO_MANIFEST_DIR").unwrap());
    let repo = manifest.join("../../..");
    let target_os = env::var("CARGO_CFG_TARGET_OS").unwrap();
    let target_arch = env::var("CARGO_CFG_TARGET_ARCH").unwrap();
    for v in [
        "DRINGG_CORE_LIB_DIR",
        "DRINGG_CORE_EXTRA_LIBS",
        "DRINGG_SYS_NO_LINK",
        "DRINGG_CORE_INCLUDE_DIR",
        "CC",
    ] {
        println!("cargo:rerun-if-env-changed={v}");
    }

    let include = env::var_os("DRINGG_CORE_INCLUDE_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|| repo.join("core/include"));
    println!("cargo:rerun-if-changed={}", include.join("dringg/dringg.h").display());
    println!("cargo:include={}", include.display());

    if env::var("DRINGG_SYS_NO_LINK").as_deref() != Ok("1") {
        let os = if target_os == "macos" { "macos" } else { target_os.as_str() };
        let dir = env::var_os("DRINGG_CORE_LIB_DIR")
            .map(PathBuf::from)
            .unwrap_or_else(|| repo.join(format!("build/rust-spike/core-{os}-{target_arch}")));
        let lib = dir.join("libDringgCore.a");
        println!("cargo:rerun-if-changed={}", lib.display());
        if !lib.exists() {
            panic!(
                "libDringgCore.a not found in {} — build the core first (bindings/rust/README.md) \
                 or set DRINGG_CORE_LIB_DIR",
                dir.display()
            );
        }
        println!("cargo:rustc-link-search=native={}", dir.display());
        println!("cargo:rustc-link-lib=static=DringgCore");
        match target_os.as_str() {
            // Same set as bindings/swift/Package.swift.
            "macos" => {
                for l in ["c++", "sqlite3"] {
                    println!("cargo:rustc-link-lib=dylib={l}");
                }
                for f in [
                    "Foundation",
                    "CoreAudio",
                    "AudioUnit",
                    "CoreServices",
                    "AppKit",
                    "AudioToolbox",
                    "Security",
                    "CoreFoundation",
                ] {
                    println!("cargo:rustc-link-lib=framework={f}");
                }
            }
            // As libpjproject.pc --static and core/CMakeLists.txt resolve them on ubuntu:24.04.
            "linux" => {
                for l in ["ssl", "crypto", "opus", "asound", "uuid", "sqlite3", "stdc++", "m", "pthread"] {
                    println!("cargo:rustc-link-lib=dylib={l}");
                }
            }
            // Not built or verified: see docs/architecture/decisions/0011-*.md.
            "windows" => {
                for l in ["ws2_32", "iphlpapi", "ole32", "winmm", "crypt32", "bcrypt", "advapi32", "user32"] {
                    println!("cargo:rustc-link-lib=dylib={l}");
                }
            }
            _ => {}
        }
        if let Ok(extra) = env::var("DRINGG_CORE_EXTRA_LIBS") {
            for l in extra.split_whitespace() {
                println!("cargo:rustc-link-lib={l}");
            }
        }
    }

    write_layout(&include);
}

/// `pub const C_LAYOUT: Option<&[(&str, usize)]>`: `None` when cross-compiling
/// or when no C compiler is available.
fn write_layout(include: &std::path::Path) {
    let out = PathBuf::from(env::var("OUT_DIR").unwrap());
    let none = "pub const C_LAYOUT: Option<&[(&str, usize)]> = None;\n";
    if env::var("HOST").ok() != env::var("TARGET").ok() {
        fs::write(out.join("c_layout.rs"), none).unwrap();
        return;
    }
    let fields: &[(&str, &[&str])] = &[
        (
            "dg_event",
            &[
                "struct_size", "type", "account_id", "call_id", "reg_state", "call_state", "direction",
                "media_state", "sip_status", "srtp_active", "dtmf_digit", "remote_uri", "reason", "codec",
                "transfer_state",
            ],
        ),
        (
            "dg_engine_config",
            &[
                "struct_size", "abi_version", "user_agent", "on_event", "event_user_data", "on_log",
                "log_user_data", "log_level", "udp_port", "tcp_port", "tls_port", "enable_tls", "tls_ca_file",
                "stun_server", "null_audio", "tls_insecure_skip_verify", "tls_trust_mode", "dns_servers",
                "db_path",
            ],
        ),
        (
            "dg_account_config",
            &[
                "struct_size", "display_name", "username", "domain", "auth_username", "password",
                "outbound_proxy", "transport", "srtp", "reg_expiry_sec", "register_on_add",
                "srtp_allow_insecure_signaling", "uuid",
            ],
        ),
        (
            "dg_call_stats",
            &["struct_size", "duration_ms", "rx_packets", "tx_packets", "rx_lost", "rx_jitter_usec", "rtt_usec"],
        ),
    ];
    let mut c = String::from("#include <stdio.h>\n#include <stddef.h>\n#include \"dringg/dringg.h\"\nint main(void){\n");
    for (s, fs_) in fields {
        c += &format!("printf(\"(\\\"{s}\\\", %zu),\\n\", sizeof({s}));\n");
        for f in *fs_ {
            c += &format!("printf(\"(\\\"{s}.{f}\\\", %zu),\\n\", offsetof({s}, {f}));\n");
        }
    }
    c += "printf(\"(\\\"enum\\\", %zu),\\n\", sizeof(dg_event_type));\nreturn 0;}\n";
    let src = out.join("layout.c");
    let exe = out.join("layout-probe");
    fs::write(&src, c).unwrap();
    let cc = env::var("CC").unwrap_or_else(|_| "cc".into());
    let ok = Command::new(&cc)
        .arg("-I")
        .arg(include)
        .arg(&src)
        .arg("-o")
        .arg(&exe)
        .status()
        .map(|s| s.success())
        .unwrap_or(false);
    let body = if ok {
        match Command::new(&exe).output() {
            Ok(o) if o.status.success() => format!(
                "pub const C_LAYOUT: Option<&[(&str, usize)]> = Some(&[\n{}]);\n",
                String::from_utf8_lossy(&o.stdout)
            ),
            _ => none.to_string(),
        }
    } else {
        println!("cargo:warning=no C compiler ({cc}): struct layout check skipped");
        none.to_string()
    };
    fs::write(out.join("c_layout.rs"), body).unwrap();
}
