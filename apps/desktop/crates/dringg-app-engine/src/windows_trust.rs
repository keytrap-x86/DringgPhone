use base64::{engine::general_purpose::STANDARD, Engine as _};
use std::io::Write;

pub fn configure(mut config: dringg::EngineConfig) -> dringg::EngineConfig {
    // The C core accepts PEM anchors; the native loader applies Windows root-store policy.
    let Some(directory) = config.db_path.as_ref().and_then(|p| p.parent()) else {
        return config;
    };
    let roots = rustls_native_certs::load_native_certs();
    if roots.certs.is_empty() || roots.certs.len() > 4096 {
        return config;
    }
    let mut bundle = String::new();
    for cert in roots.certs {
        if cert.len() > 65536 {
            return config;
        }
        bundle.push_str("-----BEGIN CERTIFICATE-----\n");
        let encoded = STANDARD.encode(cert.as_ref());
        for line in encoded.as_bytes().chunks(64) {
            bundle.push_str(std::str::from_utf8(line).unwrap_or_default());
            bundle.push('\n');
        }
        bundle.push_str("-----END CERTIFICATE-----\n");
        if bundle.len() > 4 * 1024 * 1024 {
            return config;
        }
    }
    if let Some(extra) = &config.tls_ca_file {
        let Ok(bytes) = std::fs::read(extra) else {
            return config;
        };
        if bytes.len() > 1024 * 1024 {
            return config;
        }
        let Ok(extra) = std::str::from_utf8(&bytes) else {
            return config;
        };
        bundle.push_str(extra);
        bundle.push('\n');
    }
    let destination = directory.join("tls-windows-roots.pem");
    let temporary = directory.join(format!(".tls-windows-roots-{}.tmp", std::process::id()));
    let result = (|| -> std::io::Result<()> {
        std::fs::create_dir_all(directory)?;
        let mut file = std::fs::OpenOptions::new()
            .write(true)
            .create_new(true)
            .open(&temporary)?;
        file.write_all(bundle.as_bytes())?;
        file.sync_all()?;
        if destination.exists() {
            std::fs::remove_file(&destination)?;
        }
        std::fs::rename(&temporary, &destination)
    })();
    if result.is_ok() {
        config.tls_ca_file = Some(destination);
        config.tls_trust_mode = dringg::TlsTrustMode::FileOnly;
    } else {
        let _ = std::fs::remove_file(temporary);
    }
    config
}
