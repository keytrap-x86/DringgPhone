//! Links the static DringgCore archive and checks the hand-written declarations
//! against the real header.
//!
//! # Library lookup (first hit wins)
//!
//! 1. `DRINGG_CORE_LIB_DIR`: a directory holding the core archive. ONE archive
//!    with dringg_core + PJSIP (+ whatever the core needs); name `libDringgCore.a`
//!    (macOS, Linux, MinGW) or `DringgCore.lib` (MSVC).
//! 2. `DRINGG_CORE_LIB_ROOT/core-<os>-<arch>/`: a directory of per-target archives
//!    (apps/desktop/.cargo/config.toml sets it to build/desktop, so every host finds its own).
//! 3. `<repo>/build/rust-binding/core-<os>-<arch>/`
//! 4. `<repo>/build/rust-spike/core-<os>-<arch>/` (the layout of the trial).
//!
//! `<os>-<arch>` is the Rust target's (`macos-aarch64`, `linux-x86_64`), except Windows x64, which is
//! `windows-x64` like the rest of the Windows build (scripts/build-core-windows.ps1).
//!
//! System libraries the archive needs are added per target OS (below);
//! `DRINGG_CORE_EXTRA_LIBS` (space-separated `-l` names, optionally `kind=name`)
//! appends more, `DRINGG_CORE_EXTRA_LIB_DIRS` (path list) adds search directories.
//! `DRINGG_SYS_NO_LINK=1` emits no link directives (compile-only checks).
//!
//! # Header checks (no bindgen, no libclang)
//! The header (`core/include`, or `DRINGG_CORE_INCLUDE_DIR`) is scanned for
//!
//! * every struct (`typedef struct NAME { ... } NAME;`) and its member names, in order,
//! * every enumerator and numeric `#define DG_*`,
//! * every `DG_API ... DG_CALL dg_*(...)` function name,
//! * the enum typedef names.
//!
//! The scan needs no compiler and always runs. When building for the host, a tiny C
//! program is compiled from the same header and prints sizeof/offsetof of every
//! struct member and the value of every constant. All of it is written to
//! `$OUT_DIR/c_layout.rs`; the crate's tests compare it with the Rust definitions, so
//! a header change makes `cargo test` FAIL instead of silently mis-reading memory.
use std::{env, fs, path::Path, path::PathBuf, process::Command};

fn main() {
    let manifest = PathBuf::from(env::var("CARGO_MANIFEST_DIR").unwrap());
    let repo = manifest.join("../../..");
    let target_os = env::var("CARGO_CFG_TARGET_OS").unwrap();
    let target_arch = env::var("CARGO_CFG_TARGET_ARCH").unwrap();
    let target_env = env::var("CARGO_CFG_TARGET_ENV").unwrap_or_default();
    for v in [
        "DRINGG_CORE_LIB_DIR",
        "DRINGG_CORE_LIB_ROOT",
        "DRINGG_CORE_EXTRA_LIBS",
        "DRINGG_CORE_EXTRA_LIB_DIRS",
        "DRINGG_SYS_NO_LINK",
        "DRINGG_SYS_ALLOW_NO_LAYOUT",
        "DRINGG_CORE_INCLUDE_DIR",
        "CC",
    ] {
        println!("cargo:rerun-if-env-changed={v}");
    }

    let include = env::var_os("DRINGG_CORE_INCLUDE_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|| repo.join("core/include"));
    let header = include.join("dringg/dringg.h");
    println!("cargo:rerun-if-changed={}", header.display());
    println!("cargo:include={}", include.display());

    if env::var("DRINGG_SYS_NO_LINK").as_deref() != Ok("1") {
        link(&repo, &target_os, &target_arch, &target_env);
    }

    let src = fs::read_to_string(&header)
        .unwrap_or_else(|e| panic!("cannot read {}: {e} (DRINGG_CORE_INCLUDE_DIR?)", header.display()));
    let parsed = parse_header(&src);
    write_layout(&include, &parsed, &target_env);
}

// ---------------------------------------------------------------------------
// Linking

/// `core-<os>-<arch>`, the per-target directory name (see the module documentation).
fn core_dir_name(target_os: &str, target_arch: &str) -> String {
    match (target_os, target_arch) {
        ("windows", "x86_64") => "core-windows-x64".to_string(),
        _ => format!("core-{target_os}-{target_arch}"),
    }
}

fn link(repo: &Path, target_os: &str, target_arch: &str, target_env: &str) {
    let file = if target_env == "msvc" { "DringgCore.lib" } else { "libDringgCore.a" };
    let dir_name = core_dir_name(target_os, target_arch);
    let candidates: Vec<PathBuf> = match (env::var_os("DRINGG_CORE_LIB_DIR"), env::var_os("DRINGG_CORE_LIB_ROOT")) {
        (Some(d), _) => vec![PathBuf::from(d)],
        (None, Some(root)) => vec![PathBuf::from(root).join(&dir_name)],
        (None, None) => vec![
            repo.join("build/rust-binding").join(&dir_name),
            repo.join("build/rust-spike").join(&dir_name),
        ],
    };
    for c in &candidates {
        println!("cargo:rerun-if-changed={}", c.join(file).display());
    }
    let Some(dir) = candidates.iter().find(|d| d.join(file).exists()) else {
        panic!(
            "{file} not found in {} -- build the core first (bindings/rust/README.md) or set DRINGG_CORE_LIB_DIR",
            candidates.iter().map(|c| c.display().to_string()).collect::<Vec<_>>().join(" or ")
        );
    };
    println!("cargo:rustc-link-search=native={}", dir.display());
    println!("cargo:rustc-link-lib=static=DringgCore");
    if let Ok(dirs) = env::var("DRINGG_CORE_EXTRA_LIB_DIRS") {
        for d in env::split_paths(&dirs) {
            println!("cargo:rustc-link-search=native={}", d.display());
        }
    }
    match target_os {
        // VERIFIED (trial + this task): same set as bindings/swift/Package.swift, plus libresolv, which the
        // core uses for DNS server discovery since CORE-039 (res_ninit / res_getservers, dns_config.cpp).
        "macos" => {
            for l in ["c++", "sqlite3", "resolv"] {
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
        // Verified in the trial's container (ubuntu:24.04), as libpjproject.pc --static and
        // core/CMakeLists.txt resolve them. Not re-run in this task (no Linux here).
        "linux" => {
            for l in ["ssl", "crypto", "opus", "asound", "uuid", "sqlite3", "stdc++", "m", "pthread"] {
                println!("cargo:rustc-link-lib=dylib={l}");
            }
        }
        // VERIFIED (BUILD-020, Windows 11 x64, MSVC 14.44): `DringgCore.lib` from
        // scripts/build-core-windows.ps1 holds dringg_core, PJSIP (pjproject.lib: pjsua2 ... the
        // bundled SRTP, resample, WebRTC AEC), OpenSSL, Opus and SQLite, all compiled /MD (the DLL
        // CRT Rust's msvc target links; no static or debug CRT inside). The Win32 import libraries
        // are exactly those the archive's undefined `__imp_*` symbols resolve to (dumpbin
        // /symbols on DringgCore.lib, matched against the SDK import libraries): ws2_32 (sockets),
        // winmm (WMME audio, timers), ole32 (CoCreateGuid), crypt32 + advapi32 (OpenSSL: system
        // certificate store, CryptoAPI random), user32 (OpenSSL's console/window station probe),
        // kernel32; uuid (GUID data, also named by a /DEFAULTLIB directive). PJSIP loads iphlpapi
        // at run time; mswsock extensions come through WSAIoctl. The C and C++ runtimes come from
        // the archive's own /DEFAULTLIB directives (MSVCRT, msvcprt, OLDNAMES). MinGW is not
        // supported by the Windows build (would need `DRINGG_CORE_EXTRA_LIBS="stdc++"` and a MinGW core).
        "windows" => {
            for l in ["ws2_32", "winmm", "ole32", "crypt32", "advapi32", "user32", "kernel32", "uuid"] {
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

// ---------------------------------------------------------------------------
// Header scan

#[derive(Default)]
struct Parsed {
    /// (struct name, member names in order)
    structs: Vec<(String, Vec<String>)>,
    /// enumerator / numeric define names
    consts: Vec<String>,
    /// enum typedef names
    enum_types: Vec<String>,
    /// function names
    functions: Vec<String>,
}

/// Removes `/* */` and `//` comments (the header has no string literals outside comments).
fn strip_comments(s: &str) -> String {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'/' && i + 1 < b.len() && b[i + 1] == b'*' {
            i += 2;
            while i + 1 < b.len() && !(b[i] == b'*' && b[i + 1] == b'/') {
                if b[i] == b'\n' {
                    out.push(b'\n');
                }
                i += 1;
            }
            i += 2;
            out.push(b' ');
        } else if b[i] == b'/' && i + 1 < b.len() && b[i + 1] == b'/' {
            while i < b.len() && b[i] != b'\n' {
                i += 1;
            }
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    String::from_utf8(out).unwrap()
}

fn is_ident(c: char) -> bool {
    c.is_ascii_alphanumeric() || c == '_'
}

/// Last identifier of a declaration such as `const char *name`, `char uuid[DG_UUID_SIZE]`.
fn member_name(decl: &str) -> Option<String> {
    let mut d = decl.trim();
    if let Some(p) = d.find('[') {
        d = d[..p].trim();
    }
    let name: String = d.chars().rev().take_while(|c| is_ident(*c)).collect::<Vec<_>>().into_iter().rev().collect();
    (!name.is_empty()).then_some(name)
}

fn parse_header(src: &str) -> Parsed {
    let text = strip_comments(src);
    let mut p = Parsed::default();

    // #define DG_NAME <numeric>
    for line in text.lines() {
        let l = line.trim_start();
        let Some(rest) = l.strip_prefix('#') else { continue };
        let Some(rest) = rest.trim_start().strip_prefix("define") else { continue };
        let mut it = rest.split_whitespace();
        let (Some(name), Some(val)) = (it.next(), it.next()) else { continue };
        let numeric = val.starts_with(|c: char| c.is_ascii_digit()) || val.starts_with('(');
        if name.starts_with("DG_") && name != "DG_API" && name != "DG_CALL" && !name.contains('(') && numeric {
            p.consts.push(name.to_string());
        }
    }

    // typedef struct NAME { ... } NAME;   typedef enum NAME { ... } NAME;
    let mut rest = text.as_str();
    while let Some(pos) = rest.find("typedef ") {
        rest = &rest[pos + "typedef ".len()..];
        let kind = if rest.starts_with("struct") {
            "struct"
        } else if rest.starts_with("enum") {
            "enum"
        } else {
            continue;
        };
        let Some(open) = rest.find('{') else { continue };
        let semi = rest.find(';').unwrap_or(rest.len());
        if semi < open {
            continue; // `typedef struct dg_engine dg_engine;`
        }
        let Some(close) = rest[open..].find('}').map(|c| c + open) else { continue };
        let body = &rest[open + 1..close];
        let after = &rest[close + 1..];
        let name = after.split(';').next().unwrap_or("").trim().to_string();
        if kind == "struct" {
            let members: Vec<String> = body.split(';').filter_map(member_name).collect();
            p.structs.push((name, members));
        } else {
            p.enum_types.push(name);
            for item in body.split(',') {
                let ident = item.split('=').next().unwrap_or("").trim();
                if !ident.is_empty() && ident.chars().all(is_ident) {
                    p.consts.push(ident.to_string());
                }
            }
        }
        rest = after;
    }

    // ... DG_CALL dg_name(
    let mut s = text.as_str();
    while let Some(pos) = s.find("DG_CALL ") {
        s = &s[pos + "DG_CALL ".len()..];
        let name: String = s.chars().take_while(|c| is_ident(*c)).collect();
        if name.starts_with("dg_") && s[name.len()..].trim_start().starts_with('(') {
            p.functions.push(name);
        }
    }
    p
}

// ---------------------------------------------------------------------------
// Output

fn rust_str_list(items: &[String]) -> String {
    items.iter().map(|i| format!("{i:?}")).collect::<Vec<_>>().join(", ")
}

/// Writes `c_layout.rs`: the scan results (always) and the compiler's numbers (host builds).
fn write_layout(include: &Path, p: &Parsed, target_env: &str) {
    let out = PathBuf::from(env::var("OUT_DIR").unwrap());
    let mut body = String::new();
    body += "/// Struct name and member names in header order (from the header text).\n";
    body += "pub const C_FIELDS: &[(&str, &[&str])] = &[\n";
    for (s, f) in &p.structs {
        body += &format!("    ({s:?}, &[{}]),\n", rust_str_list(f));
    }
    body += "];\n";
    body += &format!("pub const C_CONST_NAMES: &[&str] = &[{}];\n", rust_str_list(&p.consts));
    body += &format!("pub const C_ENUM_TYPES: &[&str] = &[{}];\n", rust_str_list(&p.enum_types));
    body += &format!("pub const C_FUNCTIONS: &[&str] = &[{}];\n", rust_str_list(&p.functions));
    let allowed = env::var("DRINGG_SYS_ALLOW_NO_LAYOUT").as_deref() == Ok("1");
    body += &format!("pub const NO_COMPILER_ALLOWED: bool = {allowed};\n");

    let none = "pub const C_LAYOUT: Option<&[(&str, u64)]> = None;\npub const C_VALUES: Option<&[(&str, i64)]> = None;\n";
    let compiled = if env::var("HOST").ok() != env::var("TARGET").ok() {
        None // cross-compiling: the probe could not run
    } else {
        probe(include, p, &out, target_env)
    };
    match compiled {
        Some((layout, values)) => {
            body += &format!("pub const C_LAYOUT: Option<&[(&str, u64)]> = Some(&[\n{layout}]);\n");
            body += &format!("pub const C_VALUES: Option<&[(&str, i64)]> = Some(&[\n{values}]);\n");
        }
        None => body += none,
    }
    fs::write(out.join("c_layout.rs"), body).unwrap();
}

/// Compiles and runs the probe; `(layout lines, value lines)` or `None` (warning printed).
fn probe(include: &Path, p: &Parsed, out: &Path, target_env: &str) -> Option<(String, String)> {
    let mut c = String::from("#include <stdio.h>\n#include <stddef.h>\n#include \"dringg/dringg.h\"\nint main(void){\n");
    for (s, fields) in &p.structs {
        c += &format!("printf(\"(\\\"{s}\\\", %llu),\\n\", (unsigned long long)sizeof({s}));\n");
        for f in fields {
            c += &format!("printf(\"(\\\"{s}.{f}\\\", %llu),\\n\", (unsigned long long)offsetof({s}, {f}));\n");
        }
    }
    for e in &p.enum_types {
        c += &format!("printf(\"(\\\"enum {e}\\\", %llu),\\n\", (unsigned long long)sizeof({e}));\n");
    }
    c += "printf(\"@@\\n\");\n";
    for k in &p.consts {
        c += &format!("printf(\"(\\\"{k}\\\", %lld),\\n\", (long long)({k}));\n");
    }
    c += "return 0;}\n";
    let src = out.join("layout.c");
    let exe = out.join(if cfg!(windows) { "layout-probe.exe" } else { "layout-probe" });
    fs::write(&src, c).unwrap();

    let compiled = if target_env == "msvc" {
        msvc_compile(include, &src, &exe, out)
    } else {
        let cc = env::var("CC").unwrap_or_else(|_| "cc".into());
        Command::new(cc).arg("-I").arg(include).arg(&src).arg("-o").arg(&exe).status().map(|s| s.success()).unwrap_or(false)
    };
    if !compiled {
        println!("cargo:warning=no usable C compiler: the struct layout check cannot run (tests fail unless DRINGG_SYS_ALLOW_NO_LAYOUT=1)");
        return None;
    }
    let Some(o) = Command::new(&exe).output().ok().filter(|o| o.status.success()) else {
        println!("cargo:warning=the struct layout probe was compiled but did not run successfully");
        return None;
    };
    // The MSVC runtime writes stdout in text mode ("\n" becomes "\r\n").
    let text = String::from_utf8_lossy(&o.stdout).replace("\r\n", "\n");
    let Some((layout, values)) = text.split_once("@@\n") else {
        println!("cargo:warning=unexpected output of the struct layout probe");
        return None;
    };
    Some((layout.to_string(), values.to_string()))
}

/// Compiles the probe with MSVC's cl.exe (VERIFIED on Windows 11 x64 with VS 2022 17.14). `CC` or a
/// cl.exe already on PATH (a developer prompt, or `pnpm` tasks, which enter the VS environment) is
/// used as is. Otherwise Visual Studio is located with vswhere and cl runs inside its VsDevCmd.bat
/// environment (x64), which also provides the INCLUDE / LIB paths cl needs.
fn msvc_compile(include: &Path, src: &Path, exe: &Path, out: &Path) -> bool {
    let args = [
        "/nologo".to_string(),
        format!("/I{}", include.display()),
        src.display().to_string(),
        format!("/Fe:{}", exe.display()),
        format!("/Fo:{}", out.join("layout.obj").display()),
    ];
    let on_path = env::var("CC").is_ok() || env::var_os("PATH").is_some_and(|p| env::split_paths(&p).any(|d| d.join("cl.exe").is_file()));
    if on_path {
        return Command::new(env::var("CC").unwrap_or_else(|_| "cl".into()))
            .args(&args)
            .current_dir(out)
            .output()
            .map(|o| o.status.success())
            .unwrap_or(false);
    }
    let Some(vsdevcmd) = find_vsdevcmd() else { return false };
    // cmd /s /c "<line>": the outer quotes are stripped and the line runs as written.
    let quoted: Vec<String> = args.iter().map(|a| format!("\"{a}\"")).collect();
    let line = format!(
        "\"\"{}\" -arch=x64 -host_arch=x64 -no_logo >nul && cl {}\"",
        vsdevcmd.display(),
        quoted.join(" ")
    );
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        Command::new("cmd")
            .args(["/d", "/s", "/c"])
            .raw_arg(&line)
            .current_dir(out)
            .output()
            .map(|o| o.status.success())
            .unwrap_or(false)
    }
    #[cfg(not(windows))]
    {
        let _ = line;
        false
    }
}

/// `<VS>\Common7\Tools\VsDevCmd.bat` of the newest Visual Studio / Build Tools with the x64 C++ toolset.
fn find_vsdevcmd() -> Option<PathBuf> {
    let pf86 = env::var_os("ProgramFiles(x86)")?;
    let vswhere = PathBuf::from(pf86).join("Microsoft Visual Studio/Installer/vswhere.exe");
    let o = Command::new(vswhere)
        .args([
            "-latest",
            "-products",
            "*",
            "-requires",
            "Microsoft.VisualStudio.Component.VC.Tools.x86.x64",
            "-property",
            "installationPath",
        ])
        .output()
        .ok()?;
    let path = String::from_utf8_lossy(&o.stdout).lines().next()?.trim().to_string();
    let bat = PathBuf::from(path).join("Common7/Tools/VsDevCmd.bat");
    bat.is_file().then_some(bat)
}
