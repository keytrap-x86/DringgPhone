//! The one error type.

use std::{
    ffi::{c_char, CStr},
    fmt,
};

use dringg_sys::*;

/// A core status code, decoded tolerantly: a status this binding does not know (a newer
/// core) is `Unknown(raw)`, never a panic.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
#[non_exhaustive]
pub enum ErrorCode {
    InvalidArgument,
    InvalidState,
    NotFound,
    AlreadyExists,
    AbiMismatch,
    Sip,
    Media,
    Storage,
    Limit,
    Internal,
    /// A status this binding does not know (newer core).
    Unknown(i32),
}

impl ErrorCode {
    /// Decodes a raw `dg_status` (non-zero).
    pub fn from_raw(s: i32) -> Self {
        match s {
            DG_ERR_INVALID_ARG => Self::InvalidArgument,
            DG_ERR_INVALID_STATE => Self::InvalidState,
            DG_ERR_NOT_FOUND => Self::NotFound,
            DG_ERR_ALREADY_EXISTS => Self::AlreadyExists,
            DG_ERR_ABI_MISMATCH => Self::AbiMismatch,
            DG_ERR_SIP => Self::Sip,
            DG_ERR_MEDIA => Self::Media,
            DG_ERR_STORAGE => Self::Storage,
            DG_ERR_LIMIT => Self::Limit,
            DG_ERR_INTERNAL => Self::Internal,
            v => Self::Unknown(v),
        }
    }

    /// The raw `dg_status` value.
    pub fn raw(self) -> i32 {
        match self {
            Self::InvalidArgument => DG_ERR_INVALID_ARG,
            Self::InvalidState => DG_ERR_INVALID_STATE,
            Self::NotFound => DG_ERR_NOT_FOUND,
            Self::AlreadyExists => DG_ERR_ALREADY_EXISTS,
            Self::AbiMismatch => DG_ERR_ABI_MISMATCH,
            Self::Sip => DG_ERR_SIP,
            Self::Media => DG_ERR_MEDIA,
            Self::Storage => DG_ERR_STORAGE,
            Self::Limit => DG_ERR_LIMIT,
            Self::Internal => DG_ERR_INTERNAL,
            Self::Unknown(v) => v,
        }
    }
}

/// A failed core call (or a rejected argument, before the core was called).
///
/// `message` is `dg_last_error_message()`, read on the calling thread immediately after the
/// failing call (it is thread-local and only valid until that thread's next `dg_*` call),
/// or the binding's own text when the failure happened before the core was called.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Error {
    pub code: ErrorCode,
    /// The raw `dg_status` (same information as `code`, for logging).
    pub raw_status: i32,
    pub message: String,
}

impl Error {
    pub(crate) fn binding(code: ErrorCode, message: impl Into<String>) -> Self {
        Self { code, raw_status: code.raw(), message: message.into() }
    }
    pub(crate) fn invalid_argument(message: impl Into<String>) -> Self {
        Self::binding(ErrorCode::InvalidArgument, message)
    }
    pub(crate) fn shut_down() -> Self {
        Self::binding(ErrorCode::InvalidState, "engine has been shut down")
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.message.is_empty() {
            write!(f, "{:?} ({})", self.code, self.raw_status)
        } else {
            write!(f, "{:?} ({}): {}", self.code, self.raw_status, self.message)
        }
    }
}
impl std::error::Error for Error {}

pub type Result<T> = std::result::Result<T, Error>;

/// Reads a C string into an owned `String` (NULL => empty, invalid UTF-8 => U+FFFD).
///
/// # Safety
/// `p` is NULL or a valid NUL-terminated string.
pub(crate) unsafe fn owned(p: *const c_char) -> String {
    if p.is_null() {
        String::new()
    } else {
        CStr::from_ptr(p).to_string_lossy().into_owned()
    }
}

/// Converts a status. MUST be called right after the failing `dg_*` call, on the same
/// thread, with no other `dg_*` call in between (the detail message is thread-local).
pub(crate) fn check(status: dg_status) -> Result<()> {
    if status == DG_OK {
        return Ok(());
    }
    // SAFETY: returns a valid, thread-local, NUL-terminated string (possibly empty).
    let message = unsafe { owned(dg_last_error_message()) };
    Err(Error { code: ErrorCode::from_raw(status), raw_status: status, message })
}

/// `dg_status_string()`: the core's name for a status code.
pub fn status_string(status: i32) -> String {
    // SAFETY: static storage.
    unsafe { owned(dg_status_string(status)) }
}
