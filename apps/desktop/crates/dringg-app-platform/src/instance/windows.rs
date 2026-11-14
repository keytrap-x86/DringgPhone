//! Single instance on Windows: a session-local named mutex decides who is primary; a named pipe carries the second
//! launch's message to it.
//!
//! OS APIs (windows-sys): `CreateMutexW` + `GetLastError` (`ERROR_ALREADY_EXISTS`); `CreateNamedPipeW`
//! (`PIPE_ACCESS_DUPLEX`, `PIPE_REJECT_REMOTE_CLIENTS`, default security descriptor: only the owner, SYSTEM and
//! administrators may write), `ConnectNamedPipe`, `DisconnectNamedPipe`, `CloseHandle`; `GetNamedPipeServerProcessId`
//! and `AllowSetForegroundWindow` (the second process, which the user just started and which therefore may take the
//! foreground, passes that right to the primary so its window can come to the front). The client side opens the pipe
//! with `std::fs::OpenOptions`.
//!
//! Verification: TYPE-CHECKED for x86_64-pc-windows-msvc only. UNVERIFIED AT RUNTIME (never run on Windows).

use super::{decode, encode, is_complete, Acquired, Endpoint, ForwardSink, Forwarded, InstanceServer, MAX_MESSAGE};
use crate::win::{wide, OwnedHandle};
use std::io::{Read, Write};
use std::os::windows::io::{AsRawHandle, FromRawHandle};
use std::time::Duration;
use windows_sys::Win32::Foundation::{GetLastError, ERROR_ALREADY_EXISTS, ERROR_PIPE_CONNECTED, INVALID_HANDLE_VALUE};
use windows_sys::Win32::Storage::FileSystem::PIPE_ACCESS_DUPLEX;
use windows_sys::Win32::System::Pipes::{
    ConnectNamedPipe, CreateNamedPipeW, DisconnectNamedPipe, GetNamedPipeServerProcessId, PIPE_READMODE_BYTE, PIPE_REJECT_REMOTE_CLIENTS,
    PIPE_TYPE_BYTE, PIPE_UNLIMITED_INSTANCES, PIPE_WAIT,
};
use windows_sys::Win32::System::Threading::CreateMutexW;
use windows_sys::Win32::UI::WindowsAndMessaging::AllowSetForegroundWindow;

pub(super) struct Server {
    pipe_name: String,
    _mutex: OwnedHandle,
    _thread: Option<std::thread::JoinHandle<()>>,
}

pub(super) fn acquire(endpoint: &Endpoint, msg: &Forwarded) -> Acquired {
    let name = wide(&endpoint.mutex_name);
    // SAFETY: `name` is a NUL-terminated UTF-16 string that outlives the call; null security attributes = default.
    let handle = unsafe { CreateMutexW(std::ptr::null(), 0, name.as_ptr()) };
    // SAFETY: reads the calling thread's last-error value right after `CreateMutexW`.
    let last = unsafe { GetLastError() };
    if handle.is_null() {
        return Acquired::Unavailable(format!("CreateMutexW failed ({last})"));
    }
    let mutex = OwnedHandle(handle);
    let pipe_name = endpoint.address.to_string_lossy().into_owned();
    if last == ERROR_ALREADY_EXISTS {
        drop(mutex);
        // The primary may still be starting: retry for about 2 s.
        for _ in 0..20 {
            if forward(&pipe_name, msg).is_ok() {
                return Acquired::Forwarded;
            }
            std::thread::sleep(Duration::from_millis(100));
        }
        // A primary holds the mutex but does not answer: exiting is still right (two instances would share one
        // database without the core's lock on Windows).
        return Acquired::Forwarded;
    }
    Acquired::Primary(InstanceServer { inner: Server { pipe_name, _mutex: mutex, _thread: None } })
}

fn forward(pipe_name: &str, msg: &Forwarded) -> std::io::Result<()> {
    let mut f = std::fs::OpenOptions::new().read(true).write(true).open(pipe_name)?;
    let mut pid = 0u32;
    // SAFETY: `f` is an open pipe client handle for the duration of the call; `pid` is a valid out pointer.
    if unsafe { GetNamedPipeServerProcessId(f.as_raw_handle() as _, &mut pid) } != 0 {
        // SAFETY: plain call with a process id; failure only means the window may not come to the front.
        unsafe { AllowSetForegroundWindow(pid) };
    }
    f.write_all(&encode(msg))?;
    let mut reply = [0u8; 3];
    f.read_exact(&mut reply)?;
    Ok(())
}

fn serve_one(pipe_name: &[u16], sink: &ForwardSink) -> bool {
    // SAFETY: `pipe_name` is NUL-terminated UTF-16; null security attributes = the default DACL (see module docs).
    let h = unsafe {
        CreateNamedPipeW(
            pipe_name.as_ptr(),
            PIPE_ACCESS_DUPLEX,
            PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
            PIPE_UNLIMITED_INSTANCES,
            4096,
            4096,
            0,
            std::ptr::null(),
        )
    };
    if h == INVALID_HANDLE_VALUE || h.is_null() {
        return false;
    }
    // SAFETY: `h` is the pipe instance just created; blocking wait for one client (no OVERLAPPED).
    let connected = unsafe { ConnectNamedPipe(h, std::ptr::null_mut()) } != 0 || unsafe { GetLastError() } == ERROR_PIPE_CONNECTED;
    // SAFETY: `h` is a valid handle we own; the File takes ownership and closes it on drop.
    let mut f = unsafe { std::fs::File::from_raw_handle(h as _) };
    if connected {
        let mut buf = Vec::with_capacity(256);
        let mut chunk = [0u8; 1024];
        let ok = loop {
            match f.read(&mut chunk) {
                Ok(0) => break true,
                Ok(n) => {
                    buf.extend_from_slice(&chunk[..n]);
                    if buf.len() > MAX_MESSAGE {
                        break false;
                    }
                    if is_complete(&buf) {
                        break true;
                    }
                }
                Err(_) => break false,
            }
        };
        if ok {
            if let Ok(msg) = decode(&buf) {
                let _ = f.write_all(b"OK\n");
                let _ = f.flush();
                sink(msg);
            }
        }
        // SAFETY: still the valid pipe handle owned by `f`.
        unsafe { DisconnectNamedPipe(f.as_raw_handle() as _) };
    }
    true
}

impl Server {
    pub(super) fn serve(&mut self, sink: ForwardSink) {
        let name = wide(&self.pipe_name);
        self._thread = std::thread::Builder::new()
            .name("dringg-instance".into())
            .spawn(move || {
                // One pipe instance at a time; a failure to create one ends the listener (logged by the caller's absence
                // of forwarded launches; the app keeps running).
                while serve_one(&name, &sink) {}
            })
            .ok();
    }
}

// The listener thread blocks in `ConnectNamedPipe` and ends with the process; the mutex handle closes on drop.
