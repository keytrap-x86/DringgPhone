//! Small Windows helpers shared by the Windows modules: UTF-16 strings, an owned `HANDLE`, and per-user registry
//! access (`HKEY_CURRENT_USER`, plus reads of `HKEY_LOCAL_MACHINE`).
//!
//! OS APIs (windows-sys): `CloseHandle`, `RegGetValueW`, `RegCreateKeyExW`, `RegSetValueExW`, `RegCloseKey`,
//! `RegDeleteKeyValueW`, `RegDeleteTreeW`.
//! Verification: TYPE-CHECKED for x86_64-pc-windows-msvc only. UNVERIFIED AT RUNTIME.

use dringg_app_core::i18n::Msg;
use dringg_app_core::tr;
use windows_sys::Win32::Foundation::{CloseHandle, ERROR_FILE_NOT_FOUND, ERROR_SUCCESS, HANDLE};
use windows_sys::Win32::System::Registry::{
    RegCloseKey, RegCreateKeyExW, RegDeleteKeyValueW, RegDeleteTreeW, RegGetValueW, RegSetValueExW, HKEY, HKEY_CURRENT_USER,
    HKEY_LOCAL_MACHINE, KEY_WRITE, REG_OPTION_NON_VOLATILE, REG_SZ, RRF_RT_REG_BINARY, RRF_RT_REG_DWORD, RRF_RT_REG_SZ,
};

/// NUL-terminated UTF-16.
pub fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

/// A kernel handle closed on drop.
pub struct OwnedHandle(pub HANDLE);

// SAFETY: a kernel object handle may be used and closed from any thread.
unsafe impl Send for OwnedHandle {}

impl Drop for OwnedHandle {
    fn drop(&mut self) {
        if !self.0.is_null() {
            // SAFETY: the handle is owned by this value and closed exactly once.
            unsafe { CloseHandle(self.0) };
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Hive {
    CurrentUser,
    LocalMachine,
}

fn hkey(h: Hive) -> HKEY {
    match h {
        Hive::CurrentUser => HKEY_CURRENT_USER,
        Hive::LocalMachine => HKEY_LOCAL_MACHINE,
    }
}

fn read_raw(hive: Hive, key: &str, name: Option<&str>, flags: u32) -> Option<Vec<u8>> {
    let k = wide(key);
    let n = name.map(wide);
    let np = n.as_ref().map(|v| v.as_ptr()).unwrap_or(std::ptr::null());
    let mut size = 0u32;
    // SAFETY: valid NUL-terminated strings; null data pointer = size query.
    let r = unsafe { RegGetValueW(hkey(hive), k.as_ptr(), np, flags, std::ptr::null_mut(), std::ptr::null_mut(), &mut size) };
    if r != ERROR_SUCCESS || size == 0 || size > 64 * 1024 {
        return None;
    }
    let mut buf = vec![0u8; size as usize];
    // SAFETY: `buf` has `size` writable bytes; `size` is updated with the bytes written.
    let r = unsafe { RegGetValueW(hkey(hive), k.as_ptr(), np, flags, std::ptr::null_mut(), buf.as_mut_ptr().cast(), &mut size) };
    if r != ERROR_SUCCESS {
        return None;
    }
    buf.truncate(size as usize);
    Some(buf)
}

/// A `REG_SZ` value (`name` None = the key's default value).
pub fn read_string(hive: Hive, key: &str, name: Option<&str>) -> Option<String> {
    let b = read_raw(hive, key, name, RRF_RT_REG_SZ)?;
    let w: Vec<u16> = b.as_chunks::<2>().0.iter().map(|c| u16::from_le_bytes(*c)).collect();
    let end = w.iter().position(|&c| c == 0).unwrap_or(w.len());
    Some(String::from_utf16_lossy(&w[..end]))
}

pub fn read_binary(hive: Hive, key: &str, name: Option<&str>) -> Option<Vec<u8>> {
    read_raw(hive, key, name, RRF_RT_REG_BINARY)
}

pub fn read_dword(hive: Hive, key: &str, name: Option<&str>) -> Option<u32> {
    let b = read_raw(hive, key, name, RRF_RT_REG_DWORD)?;
    Some(u32::from_le_bytes(b.get(..4)?.try_into().ok()?))
}

/// Writes a `REG_SZ` below `HKEY_CURRENT_USER`, creating the key.
pub fn write_string(key: &str, name: Option<&str>, value: &str) -> Result<(), String> {
    let k = wide(key);
    let mut h: HKEY = std::ptr::null_mut();
    // SAFETY: valid strings; `h` receives an open key handle that is closed below.
    let r = unsafe {
        RegCreateKeyExW(HKEY_CURRENT_USER, k.as_ptr(), 0, std::ptr::null(), REG_OPTION_NON_VOLATILE, KEY_WRITE, std::ptr::null(), &mut h, std::ptr::null_mut())
    };
    if r != ERROR_SUCCESS {
        return Err(tr!(Msg::ErrRegistryCreate, key = format!("HKCU\\{key}"), code = r));
    }
    let n = name.map(wide);
    let data = wide(value);
    // SAFETY: `h` is open; `data` holds `data.len() * 2` bytes including the terminating NUL as REG_SZ requires.
    let r = unsafe {
        RegSetValueExW(h, n.as_ref().map(|v| v.as_ptr()).unwrap_or(std::ptr::null()), 0, REG_SZ, data.as_ptr().cast(), (data.len() * 2) as u32)
    };
    // SAFETY: closes the key opened above.
    unsafe { RegCloseKey(h) };
    if r != ERROR_SUCCESS {
        return Err(tr!(Msg::ErrRegistryWrite, key = format!("HKCU\\{key}"), code = r));
    }
    Ok(())
}

/// Deletes one value below `HKEY_CURRENT_USER`; a missing value is not an error.
pub fn delete_value(key: &str, name: &str) -> Result<(), String> {
    let (k, n) = (wide(key), wide(name));
    // SAFETY: valid NUL-terminated strings.
    let r = unsafe { RegDeleteKeyValueW(HKEY_CURRENT_USER, k.as_ptr(), n.as_ptr()) };
    if r == ERROR_SUCCESS || r == ERROR_FILE_NOT_FOUND {
        Ok(())
    } else {
        Err(tr!(Msg::ErrRegistryDelete, key = format!("HKCU\\{key}\\{name}"), code = r))
    }
}

/// Deletes a key and its subkeys below `HKEY_CURRENT_USER`; a missing key is not an error.
pub fn delete_tree(key: &str) -> Result<(), String> {
    let k = wide(key);
    // SAFETY: valid NUL-terminated string.
    let r = unsafe { RegDeleteTreeW(HKEY_CURRENT_USER, k.as_ptr()) };
    if r == ERROR_SUCCESS || r == ERROR_FILE_NOT_FOUND {
        Ok(())
    } else {
        Err(tr!(Msg::ErrRegistryDelete, key = format!("HKCU\\{key}"), code = r))
    }
}
