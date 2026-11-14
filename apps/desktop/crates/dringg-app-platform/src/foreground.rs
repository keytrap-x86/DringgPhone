//! Bringing the app's own window in front of every other window when a call comes in (owner requirement 2026-11-14:
//! "always push the caller window in front when a call is received").
//!
//! Windows refuses `SetForegroundWindow` from a process that is not in the foreground (foreground lock), so asking
//! nicely is not enough for an incoming call. [`raise`] therefore: restores a minimised window, tries the normal
//! activation, retries with the input queues of the foreground thread and ours attached (the documented way to pass
//! the lock), and in every case puts the window at the top of the z-order with `HWND_TOPMOST`. While `keep_on_top` is
//! set the window stays above the others (the ringing period); [`release`] returns it to the normal z-order. If focus
//! could not be taken the taskbar button flashes until the window is activated.
//!
//! The window is found by process id and exact title (`EnumWindows`), so this module needs no handle from the UI
//! toolkit. Other platforms: no-ops (GPUI's `activate_window` is enough on macOS; Linux compositors decide themselves).
//!
//! OS APIs (windows-sys): `EnumWindows`, `GetWindowThreadProcessId`, `GetWindowTextW`, `IsIconic`, `ShowWindow`,
//! `SetForegroundWindow`, `GetForegroundWindow`, `BringWindowToTop`, `SetWindowPos`, `FlashWindowEx`,
//! `AttachThreadInput`, `GetCurrentThreadId`, `GetCurrentProcessId`.
//! Verification: TYPE-CHECKED for x86_64-pc-windows-msvc; runtime behaviour checked by the owner on Windows 11.

/// What [`raise`] achieved.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Raised {
    /// The window is in front and has keyboard focus.
    Focused,
    /// The window is in front of the others; the OS did not hand over keyboard focus (taskbar button flashes).
    OnTop,
    /// No window with that title belongs to this process.
    NotFound,
    /// Nothing to do on this platform.
    Unsupported,
}

#[cfg(not(windows))]
pub fn raise(_title: &str, _keep_on_top: bool) -> Raised {
    Raised::Unsupported
}

#[cfg(not(windows))]
pub fn release(_title: &str) {}

#[cfg(windows)]
pub use imp::{raise, release};

#[cfg(windows)]
mod imp {
    use super::Raised;
    use windows_sys::core::BOOL;
    use windows_sys::Win32::Foundation::{HWND, LPARAM};
    use windows_sys::Win32::System::Threading::{AttachThreadInput, GetCurrentProcessId, GetCurrentThreadId};
    use windows_sys::Win32::UI::WindowsAndMessaging::{
        BringWindowToTop, EnumWindows, FlashWindowEx, GetForegroundWindow, GetWindowTextW, GetWindowThreadProcessId, IsIconic,
        SetForegroundWindow, SetWindowPos, ShowWindow, FLASHWINFO, FLASHW_TIMERNOFG, FLASHW_TRAY, HWND_NOTOPMOST, HWND_TOPMOST,
        SWP_NOACTIVATE, SWP_NOMOVE, SWP_NOSIZE, SWP_SHOWWINDOW, SW_RESTORE, SW_SHOW,
    };

    struct Search {
        pid: u32,
        title: Vec<u16>,
        found: HWND,
    }

    unsafe extern "system" fn visit(hwnd: HWND, lparam: LPARAM) -> BOOL {
        // SAFETY: `lparam` is the `&mut Search` passed by `find`, alive for the whole (synchronous) enumeration.
        let search = unsafe { &mut *(lparam as *mut Search) };
        let mut pid = 0u32;
        // SAFETY: `hwnd` comes from the enumeration; `pid` is a valid out pointer.
        unsafe { GetWindowThreadProcessId(hwnd, &mut pid) };
        if pid != search.pid {
            return 1;
        }
        let mut buf = [0u16; 256];
        // SAFETY: the buffer length passed matches the buffer.
        let n = unsafe { GetWindowTextW(hwnd, buf.as_mut_ptr(), buf.len() as i32) };
        if n > 0 && buf[..n as usize] == search.title[..] {
            search.found = hwnd;
            return 0; // stop
        }
        1
    }

    fn find(title: &str) -> Option<HWND> {
        // SAFETY: no preconditions.
        let pid = unsafe { GetCurrentProcessId() };
        let mut search = Search { pid, title: title.encode_utf16().collect(), found: std::ptr::null_mut() };
        // SAFETY: the callback only dereferences `lparam` as the `Search` it points to, during this call.
        unsafe { EnumWindows(Some(visit), &mut search as *mut Search as LPARAM) };
        (!search.found.is_null()).then_some(search.found)
    }

    fn is_foreground(hwnd: HWND) -> bool {
        // SAFETY: no preconditions.
        unsafe { GetForegroundWindow() == hwnd }
    }

    pub fn raise(title: &str, keep_on_top: bool) -> Raised {
        let Some(hwnd) = find(title) else { return Raised::NotFound };
        // SAFETY: `hwnd` is a live top-level window of this process (just enumerated); every call below takes plain
        // handles and flags, and a window destroyed meanwhile only makes the calls fail.
        unsafe {
            ShowWindow(hwnd, if IsIconic(hwnd) != 0 { SW_RESTORE } else { SW_SHOW });
            // In front of everything, whatever the foreground lock says.
            SetWindowPos(hwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW);
            if !keep_on_top {
                SetWindowPos(hwnd, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW);
            }
            SetForegroundWindow(hwnd);
            if !is_foreground(hwnd) {
                let foreground = GetForegroundWindow();
                let other = if foreground.is_null() { 0 } else { GetWindowThreadProcessId(foreground, std::ptr::null_mut()) };
                let ours = GetCurrentThreadId();
                if other != 0 && other != ours && AttachThreadInput(other, ours, 1) != 0 {
                    BringWindowToTop(hwnd);
                    SetForegroundWindow(hwnd);
                    AttachThreadInput(other, ours, 0);
                }
            }
            if is_foreground(hwnd) {
                return Raised::Focused;
            }
            let info = FLASHWINFO {
                cbSize: std::mem::size_of::<FLASHWINFO>() as u32,
                hwnd,
                dwFlags: FLASHW_TRAY | FLASHW_TIMERNOFG,
                uCount: 0,
                dwTimeout: 0,
            };
            FlashWindowEx(&info);
        }
        Raised::OnTop
    }

    pub fn release(title: &str) {
        let Some(hwnd) = find(title) else { return };
        // SAFETY: as in `raise`.
        unsafe { SetWindowPos(hwnd, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE) };
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[cfg(not(windows))]
    #[test]
    fn other_platforms_do_nothing() {
        assert_eq!(raise("Dringg Phone", true), Raised::Unsupported);
        release("Dringg Phone");
    }

    #[cfg(windows)]
    #[test]
    fn unknown_title_is_not_found() {
        assert_eq!(raise("no window of this test process has this title 7f3a", false), Raised::NotFound);
        release("no window of this test process has this title 7f3a");
    }
}
