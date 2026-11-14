//! Single instance: the first process of an application id becomes the PRIMARY and listens; a second launch of the
//! same id forwards its call links (or just "activate") to the primary and exits. Keyed by `AppIdentity`, so a dev
//! build and the production build run side by side.
//!
//! | OS | Transport | Verification |
//! |---|---|---|
//! | Linux | Unix-domain socket `$XDG_RUNTIME_DIR/<app id>.instance.sock` (mode 0600; the runtime dir is 0700 and per user), fallback `<data dir>/instance.sock` | RUN in the Linux container (two processes) |
//! | macOS (development only) | Unix-domain socket `<data dir>/instance.sock` | RUN on macOS (two processes of the test binary) |
//! | Windows | named mutex `Local\<app id>.instance` (session-local) + named pipe `\\.\pipe\<app id>.<user>.instance` (local clients only); the second process grants the primary the foreground right (`AllowSetForegroundWindow`) | TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT RUNTIME |
//!
//! The wire protocol ([`encode`]/[`decode`]) is pure and unit-tested; it is self-delimiting (`END` line) and bounded
//! ([`MAX_MESSAGE`] bytes, [`MAX_LINKS`] links), and a garbage or oversized message is dropped without effect. The
//! primary never trusts a forwarded link: it goes through `links::parse_call_link` and only pre-fills the dial field.

#[cfg(unix)]
mod unix;
#[cfg(windows)]
mod windows;

use crate::links::MAX_LINK_LEN;
use dringg_app_core::platform::AppIdentity;
use std::path::{Path, PathBuf};

pub const MAGIC: &str = "DRINGG-INSTANCE/1";
/// Largest accepted message (bytes).
pub const MAX_MESSAGE: usize = 8 * 1024;
/// Most links forwarded by one launch.
pub const MAX_LINKS: usize = 8;

/// What a second launch hands to the primary: always "activate"; plus its call links (raw, untrusted).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Forwarded {
    pub links: Vec<String>,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum ProtocolError {
    TooLarge,
    NotAscii,
    BadMagic,
    Incomplete,
    BadLine,
    TooManyLinks,
    BadEncoding,
}

fn pct_encode(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for b in s.bytes() {
        if (0x21..0x7F).contains(&b) && b != b'%' {
            out.push(b as char);
        } else {
            out.push_str(&format!("%{b:02X}"));
        }
    }
    out
}

fn pct_decode(s: &str) -> Result<String, ProtocolError> {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' {
            let h = b.get(i + 1..i + 3).ok_or(ProtocolError::BadEncoding)?;
            let h = std::str::from_utf8(h).map_err(|_| ProtocolError::BadEncoding)?;
            out.push(u8::from_str_radix(h, 16).map_err(|_| ProtocolError::BadEncoding)?);
            i += 3;
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    String::from_utf8(out).map_err(|_| ProtocolError::BadEncoding)
}

/// `DRINGG-INSTANCE/1\nACTIVATE\nLINK <pct-encoded>\n…END\n`. Links beyond [`MAX_LINKS`] or longer than
/// [`MAX_LINK_LEN`] are not sent.
pub fn encode(msg: &Forwarded) -> Vec<u8> {
    let mut s = format!("{MAGIC}\nACTIVATE\n");
    for l in msg.links.iter().filter(|l| l.len() <= MAX_LINK_LEN).take(MAX_LINKS) {
        s.push_str("LINK ");
        s.push_str(&pct_encode(l));
        s.push('\n');
    }
    s.push_str("END\n");
    s.into_bytes()
}

/// True once `buf` holds a complete message (the transports stop reading there).
pub fn is_complete(buf: &[u8]) -> bool {
    buf.ends_with(b"\nEND\n")
}

/// Strict parser: anything unexpected is an error and the message is dropped.
pub fn decode(bytes: &[u8]) -> Result<Forwarded, ProtocolError> {
    if bytes.len() > MAX_MESSAGE {
        return Err(ProtocolError::TooLarge);
    }
    if !bytes.is_ascii() {
        return Err(ProtocolError::NotAscii);
    }
    let text = std::str::from_utf8(bytes).map_err(|_| ProtocolError::NotAscii)?;
    if !text.ends_with("\nEND\n") {
        return Err(ProtocolError::Incomplete);
    }
    let mut lines = text[..text.len() - 1].split('\n');
    if lines.next() != Some(MAGIC) {
        return Err(ProtocolError::BadMagic);
    }
    let mut out = Forwarded::default();
    let mut ended = false;
    for line in lines {
        if ended {
            return Err(ProtocolError::BadLine);
        }
        match line {
            "ACTIVATE" => {}
            "END" => ended = true,
            l => {
                let enc = l.strip_prefix("LINK ").ok_or(ProtocolError::BadLine)?;
                if out.links.len() == MAX_LINKS {
                    return Err(ProtocolError::TooManyLinks);
                }
                let link = pct_decode(enc)?;
                if link.len() > MAX_LINK_LEN {
                    return Err(ProtocolError::TooLarge);
                }
                out.links.push(link);
            }
        }
    }
    if !ended {
        return Err(ProtocolError::Incomplete);
    }
    Ok(out)
}

/// Where the instance endpoint of an identity lives.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Endpoint {
    /// Unix: the socket path. Windows: the pipe name (`\\.\pipe\…`).
    pub address: PathBuf,
    /// Windows: the mutex name. Unix: unused.
    pub mutex_name: String,
}

impl Endpoint {
    /// Linux: `$XDG_RUNTIME_DIR/<app id>.instance.sock` when the runtime dir exists, else `<data dir>/instance.sock`;
    /// macOS: `<data dir>/instance.sock`; Windows: names derived from the id and the user.
    pub fn for_identity(identity: &AppIdentity, data_dir: &Path, runtime_dir: Option<&Path>, user: &str) -> Endpoint {
        let id = identity.app_id();
        let mutex_name = format!("Local\\{id}.instance");
        if cfg!(windows) {
            let user: String = user.chars().map(|c| if c.is_ascii_alphanumeric() { c } else { '_' }).take(64).collect();
            return Endpoint { address: PathBuf::from(format!(r"\\.\pipe\{id}.{user}.instance")), mutex_name };
        }
        let address = match runtime_dir.filter(|d| cfg!(target_os = "linux") && d.is_dir()) {
            Some(d) => d.join(format!("{id}.instance.sock")),
            None => data_dir.join("instance.sock"),
        };
        Endpoint { address, mutex_name }
    }

    /// From the environment (`XDG_RUNTIME_DIR`, `USERNAME`).
    pub fn from_environment(identity: &AppIdentity, data_dir: &Path) -> Endpoint {
        let runtime = std::env::var_os("XDG_RUNTIME_DIR").filter(|v| !v.is_empty()).map(PathBuf::from);
        let user = std::env::var("USERNAME").or_else(|_| std::env::var("USER")).unwrap_or_default();
        Self::for_identity(identity, data_dir, runtime.as_deref(), &user)
    }
}

/// Called (on the listener thread) for every valid message from a second launch.
pub type ForwardSink = Box<dyn Fn(Forwarded) + Send + Sync>;

/// The outcome of [`acquire`].
pub enum Acquired {
    /// This process is the primary; call [`InstanceServer::serve`] to receive forwarded launches.
    Primary(InstanceServer),
    /// Another process is the primary and got the message: exit now.
    Forwarded,
    /// Single instance could not be set up (reason); the app runs anyway.
    Unavailable(String),
}

/// The primary's listener. Dropping it stops listening (Unix: removes the socket file).
pub struct InstanceServer {
    #[cfg(unix)]
    inner: unix::Server,
    #[cfg(windows)]
    inner: windows::Server,
    #[cfg(not(any(unix, windows)))]
    _never: std::convert::Infallible,
}

impl InstanceServer {
    /// Starts the listener thread; `sink` receives every valid forwarded launch.
    pub fn serve(&mut self, sink: ForwardSink) {
        self.inner.serve(sink)
    }
}

/// Becomes the primary, or forwards `msg` to the running primary.
pub fn acquire(endpoint: &Endpoint, msg: &Forwarded) -> Acquired {
    #[cfg(unix)]
    {
        unix::acquire(&endpoint.address, msg)
    }
    #[cfg(windows)]
    {
        windows::acquire(endpoint, msg)
    }
    #[cfg(not(any(unix, windows)))]
    {
        let _ = (endpoint, msg);
        Acquired::Unavailable("not supported on this OS".into())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn round_trip() {
        let m = Forwarded { links: vec!["sip:a@b".into(), "tel:+1 555".into(), "sip:x%y@z\r\n".into()] };
        let wire = encode(&m);
        assert!(wire.is_ascii());
        assert!(is_complete(&wire));
        assert_eq!(decode(&wire), Ok(m));
        assert_eq!(decode(&encode(&Forwarded::default())), Ok(Forwarded::default()));
        let text = String::from_utf8(encode(&Forwarded { links: vec!["tel:1 2".into()] })).unwrap();
        assert_eq!(text, "DRINGG-INSTANCE/1\nACTIVATE\nLINK tel:1%202\nEND\n");
    }

    #[test]
    fn encode_limits() {
        let many = Forwarded { links: (0..20).map(|i| format!("tel:{i}")).collect() };
        assert_eq!(decode(&encode(&many)).unwrap().links.len(), MAX_LINKS);
        let long = Forwarded { links: vec!["x".repeat(MAX_LINK_LEN + 1), "tel:1".into()] };
        assert_eq!(decode(&encode(&long)).unwrap().links, ["tel:1"]);
    }

    #[test]
    fn garbage_and_oversized_messages_are_rejected() {
        use ProtocolError::*;
        let rows: Vec<(Vec<u8>, ProtocolError)> = vec![
            (b"".to_vec(), Incomplete),
            (b"hello\n".to_vec(), Incomplete),
            (b"GET / HTTP/1.1\r\n\r\nEND\n".to_vec(), BadMagic),
            (b"DRINGG-INSTANCE/2\nACTIVATE\nEND\n".to_vec(), BadMagic),
            (b"DRINGG-INSTANCE/1\nACTIVATE\n".to_vec(), Incomplete),
            (b"DRINGG-INSTANCE/1\nRUN calc.exe\nEND\n".to_vec(), BadLine),
            (b"DRINGG-INSTANCE/1\nEND\nLINK tel:1\nEND\n".to_vec(), BadLine),
            (b"DRINGG-INSTANCE/1\nLINK tel:%ZZ\nEND\n".to_vec(), BadEncoding),
            (b"DRINGG-INSTANCE/1\nLINK tel:%FF\nEND\n".to_vec(), BadEncoding),
            ("DRINGG-INSTANCE/1\nLINK t\u{e9}l\nEND\n".as_bytes().to_vec(), NotAscii),
            (vec![b'A'; MAX_MESSAGE + 1], TooLarge),
        ];
        for (bytes, want) in rows {
            assert_eq!(decode(&bytes), Err(want), "{:?}", String::from_utf8_lossy(&bytes[..bytes.len().min(40)]));
        }
        let mut too_many = format!("{MAGIC}\n");
        for _ in 0..=MAX_LINKS {
            too_many.push_str("LINK tel:1\n");
        }
        too_many.push_str("END\n");
        assert_eq!(decode(too_many.as_bytes()), Err(TooManyLinks));
        let long_link = format!("{MAGIC}\nLINK {}\nEND\n", "1".repeat(MAX_LINK_LEN + 1));
        assert_eq!(decode(long_link.as_bytes()), Err(TooLarge));
    }

    #[test]
    fn endpoints_are_keyed_by_identity() {
        let dev = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        let prod = AppIdentity::production();
        let data = Path::new("/data/x");
        let a = Endpoint::for_identity(&dev, &dev.data_directory(data), None, "bob");
        let b = Endpoint::for_identity(&prod, &prod.data_directory(data), None, "bob");
        assert_ne!(a, b);
        assert_ne!(a.mutex_name, b.mutex_name);
        if cfg!(windows) {
            assert_eq!(a.address, PathBuf::from(r"\\.\pipe\org.dringg.phone.desktop.dev.bob.instance"));
            assert_eq!(a.mutex_name, r"Local\org.dringg.phone.desktop.dev.instance");
        } else {
            assert_eq!(a.address, Path::new("/data/x/DringgPhoneDesktop.dev/instance.sock"));
        }
    }

    #[test]
    #[cfg(target_os = "linux")]
    fn linux_prefers_the_runtime_dir() {
        let dev = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        let tmp = std::env::temp_dir();
        let e = Endpoint::for_identity(&dev, Path::new("/data"), Some(&tmp), "u");
        assert_eq!(e.address, tmp.join("org.dringg.phone.desktop.dev.instance.sock"));
        let e = Endpoint::for_identity(&dev, Path::new("/data"), Some(Path::new("/nonexistent-runtime")), "u");
        assert_eq!(e.address, Path::new("/data/instance.sock"));
    }
}
