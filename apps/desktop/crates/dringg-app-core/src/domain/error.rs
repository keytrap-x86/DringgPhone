use std::fmt;

/// Status codes of the core ABI (`dg_status`), plus `Other` for errors that did not come from the core.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum ErrorKind {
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
    /// Not a core status (adapter or platform failure).
    Other,
    Unknown(i32),
}

impl ErrorKind {
    pub fn from_raw(raw: i32) -> ErrorKind {
        match raw {
            1 => Self::InvalidArgument,
            2 => Self::InvalidState,
            3 => Self::NotFound,
            4 => Self::AlreadyExists,
            5 => Self::AbiMismatch,
            6 => Self::Sip,
            7 => Self::Media,
            8 => Self::Storage,
            9 => Self::Limit,
            100 => Self::Internal,
            other => Self::Unknown(other),
        }
    }
}

/// A failed engine operation. `message` comes from the core (never contains secrets) and is untrusted text.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct EngineError {
    pub kind: ErrorKind,
    /// The raw status number (0 when not from the core).
    pub status: i32,
    pub message: String,
}

impl EngineError {
    pub fn new(kind: ErrorKind, message: impl Into<String>) -> EngineError {
        EngineError { kind, status: 0, message: message.into() }
    }
    pub fn from_status(status: i32, message: impl Into<String>) -> EngineError {
        EngineError { kind: ErrorKind::from_raw(status), status, message: message.into() }
    }
}

impl fmt::Display for EngineError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{:?}({}): {}", self.kind, self.status, self.message)
    }
}

impl std::error::Error for EngineError {}

pub type EngineResult<T> = Result<T, EngineError>;

/// An error in a form the UI can show directly.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct PresentableError {
    pub title: String,
    pub detail: String,
    pub code: Option<ErrorKind>,
}

impl PresentableError {
    pub fn new(title: impl Into<String>, detail: impl Into<String>) -> PresentableError {
        PresentableError { title: title.into(), detail: detail.into(), code: None }
    }

    /// `action` is a short verb phrase ("Place call"). Never includes secrets: the message comes from the core.
    pub fn from_engine(e: &EngineError, action: &str) -> PresentableError {
        let hint = match e.kind {
            ErrorKind::InvalidArgument => "The value was rejected.",
            ErrorKind::InvalidState => "The phone engine is not in a state that allows this.",
            ErrorKind::NotFound => "The account or call no longer exists.",
            ErrorKind::AlreadyExists => "Another phone engine is already running.",
            ErrorKind::Sip => "The SIP request failed.",
            ErrorKind::Media => "Audio setup failed.",
            _ => "The phone engine reported an error.",
        };
        let detail = if e.message.is_empty() { hint.to_string() } else { format!("{hint} {}", e.message) };
        PresentableError { title: format!("{action} failed"), detail, code: Some(e.kind) }
    }

    pub fn engine_not_running(action: &str) -> PresentableError {
        PresentableError::new(format!("{action} failed"), "The phone engine is not running.")
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // From PresentationTests.testPresentableErrorFromForeignError (adapted: foreign errors are `Other`).
    #[test]
    fn presentable_error_mapping() {
        let e = PresentableError::from_engine(&EngineError::new(ErrorKind::Other, "boom"), "Answer");
        assert_eq!(e.title, "Answer failed");
        assert_eq!(e.code, Some(ErrorKind::Other));
        let e = PresentableError::from_engine(&EngineError::from_status(1, "invalid destination"), "Place call");
        assert_eq!(e.detail, "The value was rejected. invalid destination");
        let e = PresentableError::from_engine(&EngineError::from_status(7, ""), "Hold");
        assert_eq!(e.detail, "Audio setup failed.");
        assert_eq!(ErrorKind::from_raw(100), ErrorKind::Internal);
        assert_eq!(ErrorKind::from_raw(-5), ErrorKind::Unknown(-5));
    }
}
