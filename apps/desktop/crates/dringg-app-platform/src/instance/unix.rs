//! Single instance over a Unix-domain socket (Linux; macOS for development). std only, no `unsafe`.
//!
//! OS APIs: `bind(2)`/`connect(2)`/`accept(2)` on `AF_UNIX` through `std::os::unix::net`, `chmod` (0600) through
//! `std::fs::set_permissions`.
//! Verification: RUN on macOS (unit tests + two processes of the integration test binary); RUN in the Linux container
//! (same tests); TYPE-CHECKED for x86_64/aarch64-unknown-linux-gnu.
//!
//! Stale sockets: when `bind` reports the address in use but nobody accepts (`connect` refused or the file is gone),
//! the file is a leftover of a crashed primary and is removed (only if it IS a socket; a regular file of that name is
//! never deleted) and `bind` is retried once.

use super::{decode, encode, is_complete, Acquired, ForwardSink, Forwarded, InstanceServer, MAX_MESSAGE};
use std::io::{ErrorKind, Read, Write};
use std::os::unix::fs::{FileTypeExt, PermissionsExt};
use std::os::unix::net::{UnixListener, UnixStream};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::time::Duration;

const IO_TIMEOUT: Duration = Duration::from_secs(2);

pub(super) struct Server {
    path: PathBuf,
    listener: Option<UnixListener>,
    stop: Arc<AtomicBool>,
    thread: Option<std::thread::JoinHandle<()>>,
}

fn bind(path: &Path) -> std::io::Result<UnixListener> {
    let l = UnixListener::bind(path)?;
    // The runtime dir is already private (0700); the socket is made owner-only as well.
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600))?;
    Ok(l)
}

fn is_socket(path: &Path) -> bool {
    std::fs::symlink_metadata(path).map(|m| m.file_type().is_socket()).unwrap_or(false)
}

/// Sends `msg` and waits for the primary's `OK`.
pub(super) fn forward(path: &Path, msg: &Forwarded) -> std::io::Result<()> {
    let mut s = UnixStream::connect(path)?;
    s.set_write_timeout(Some(IO_TIMEOUT))?;
    s.set_read_timeout(Some(IO_TIMEOUT))?;
    s.write_all(&encode(msg))?;
    let mut reply = [0u8; 3];
    s.read_exact(&mut reply)?;
    if &reply == b"OK\n" {
        Ok(())
    } else {
        Err(std::io::Error::new(ErrorKind::InvalidData, "unexpected reply"))
    }
}

pub(super) fn acquire(path: &Path, msg: &Forwarded) -> Acquired {
    if let Some(dir) = path.parent() {
        if let Err(e) = std::fs::create_dir_all(dir) {
            return Acquired::Unavailable(format!("cannot create {}: {e}", dir.display()));
        }
    }
    for attempt in 0..2 {
        match bind(path) {
            Ok(l) => return Acquired::Primary(InstanceServer { inner: Server { path: path.to_path_buf(), listener: Some(l), stop: Arc::default(), thread: None } }),
            Err(e) if e.kind() == ErrorKind::AddrInUse => match forward(path, msg) {
                Ok(()) => return Acquired::Forwarded,
                Err(fe) if attempt == 0 && matches!(fe.kind(), ErrorKind::ConnectionRefused | ErrorKind::NotFound) => {
                    if is_socket(path) {
                        let _ = std::fs::remove_file(path); // stale: the primary is gone
                    } else if path.exists() {
                        return Acquired::Unavailable(format!("{} exists and is not a socket", path.display()));
                    }
                }
                Err(fe) => return Acquired::Unavailable(format!("another instance did not answer: {fe}")),
            },
            Err(e) => return Acquired::Unavailable(format!("cannot listen on {}: {e}", path.display())),
        }
    }
    Acquired::Unavailable("the instance socket could not be taken over".into())
}

/// Reads one bounded, self-delimited message.
fn read_message(s: &mut UnixStream) -> Option<Vec<u8>> {
    s.set_read_timeout(Some(IO_TIMEOUT)).ok()?;
    let mut buf = Vec::with_capacity(256);
    let mut chunk = [0u8; 1024];
    loop {
        match s.read(&mut chunk) {
            Ok(0) => break,
            Ok(n) => {
                buf.extend_from_slice(&chunk[..n]);
                if buf.len() > MAX_MESSAGE {
                    return None;
                }
                if is_complete(&buf) {
                    break;
                }
            }
            Err(_) => return None,
        }
    }
    Some(buf)
}

impl Server {
    pub(super) fn serve(&mut self, sink: ForwardSink) {
        let Some(listener) = self.listener.take() else { return };
        let stop = self.stop.clone();
        self.thread = std::thread::Builder::new()
            .name("dringg-instance".into())
            .spawn(move || {
                for conn in listener.incoming() {
                    if stop.load(Ordering::SeqCst) {
                        break;
                    }
                    let Ok(mut s) = conn else { continue };
                    let Some(bytes) = read_message(&mut s) else { continue };
                    if let Ok(msg) = decode(&bytes) {
                        let _ = s.set_write_timeout(Some(IO_TIMEOUT));
                        let _ = s.write_all(b"OK\n");
                        sink(msg);
                    }
                }
            })
            .ok();
    }
}

impl Drop for Server {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::SeqCst);
        if let Some(t) = self.thread.take() {
            // Wake `accept` and wait for the thread; if the socket file was removed meanwhile (nothing can wake it),
            // the thread is left blocked and ends with the process.
            if UnixStream::connect(&self.path).is_ok() {
                let _ = t.join();
            }
        }
        if is_socket(&self.path) {
            let _ = std::fs::remove_file(&self.path);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::super::{acquire, Acquired, Endpoint, Forwarded, MAX_MESSAGE};
    use super::{forward, is_socket, UnixStream, Write, PathBuf, Duration, PermissionsExt};
    use std::sync::mpsc;

    fn tmp(name: &str) -> PathBuf {
        let d = std::env::temp_dir().join(format!("dringg-inst-{}-{name}", std::process::id()));
        let _ = std::fs::remove_dir_all(&d);
        std::fs::create_dir_all(&d).unwrap();
        d.join("i.sock")
    }

    #[test]
    fn primary_then_forward_then_cleanup() {
        let path = tmp("fwd");
        let Acquired::Primary(mut server) = acquire(&Endpoint { address: path.clone(), mutex_name: String::new() }, &Forwarded::default()) else { panic!("primary") };
        let mode = std::fs::metadata(&path).unwrap().permissions().mode() & 0o777;
        assert_eq!(mode, 0o600);
        let (tx, rx) = mpsc::channel();
        let tx = std::sync::Mutex::new(tx);
        server.serve(Box::new(move |m| {
            let _ = tx.lock().unwrap().send(m);
        }));
        let msg = Forwarded { links: vec!["tel:600".into()] };
        assert!(matches!(acquire(&Endpoint { address: path.clone(), mutex_name: String::new() }, &msg), Acquired::Forwarded));
        assert_eq!(rx.recv_timeout(Duration::from_secs(5)).unwrap(), msg);
        drop(server);
        assert!(!path.exists(), "socket removed on drop");
    }

    #[test]
    fn drop_does_not_hang_when_the_socket_file_was_removed() {
        let path = tmp("removed");
        let Acquired::Primary(mut server) = acquire(&Endpoint { address: path.clone(), mutex_name: String::new() }, &Forwarded::default()) else { panic!() };
        server.serve(Box::new(|_| {}));
        std::fs::remove_file(&path).unwrap();
        drop(server); // must return
    }

    #[test]
    fn stale_socket_is_taken_over() {
        let path = tmp("stale");
        // A socket file whose listener is gone (as after a crash): bind, then drop without cleanup.
        {
            let l = std::os::unix::net::UnixListener::bind(&path).unwrap();
            drop(l);
        }
        assert!(is_socket(&path));
        assert!(matches!(acquire(&Endpoint { address: path.clone(), mutex_name: String::new() }, &Forwarded::default()), Acquired::Primary(_)));
    }

    #[test]
    fn regular_file_is_never_deleted() {
        let path = tmp("file");
        std::fs::write(&path, b"not a socket").unwrap();
        assert!(matches!(acquire(&Endpoint { address: path.clone(), mutex_name: String::new() }, &Forwarded::default()), Acquired::Unavailable(_)));
        assert_eq!(std::fs::read(&path).unwrap(), b"not a socket");
    }

    #[test]
    fn garbage_and_oversized_clients_are_ignored_and_the_server_keeps_working() {
        let path = tmp("garbage");
        let Acquired::Primary(mut server) = acquire(&Endpoint { address: path.clone(), mutex_name: String::new() }, &Forwarded::default()) else { panic!() };
        let (tx, rx) = mpsc::channel();
        let tx = std::sync::Mutex::new(tx);
        server.serve(Box::new(move |m| {
            let _ = tx.lock().unwrap().send(m);
        }));
        // Garbage, then an oversized stream, then a client that sends nothing and hangs up.
        let mut g = UnixStream::connect(&path).unwrap();
        g.write_all(b"GET / HTTP/1.1\r\n\r\nEND\n").unwrap();
        drop(g);
        let mut big = UnixStream::connect(&path).unwrap();
        let _ = big.write_all(&vec![b'A'; MAX_MESSAGE * 2]);
        drop(big);
        drop(UnixStream::connect(&path).unwrap());
        assert!(rx.recv_timeout(Duration::from_millis(300)).is_err(), "nothing delivered");
        let msg = Forwarded { links: vec!["sip:a@b".into()] };
        forward(&path, &msg).unwrap();
        assert_eq!(rx.recv_timeout(Duration::from_secs(5)).unwrap(), msg);
    }
}
