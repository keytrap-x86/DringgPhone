//! Fixed-size C `char` arrays inside ABI structs (saved accounts, history, audio devices).
//!
//! Writing: a value that does not fit with its NUL terminator, or that contains a NUL,
//! is an `InvalidArgument` error; nothing is ever truncated and nothing overflows (the
//! core would reject a truncated value too: it must not silently store a different one).
//! Reading: bounded by the array, stops at the first NUL, invalid UTF-8 is repaired with
//! U+FFFD (the core already sanitises, but a binding must not trust it).

use std::ffi::{c_char, CString};

use crate::error::{Error, Result};

/// Writes `value` into `dst` (NUL-terminated, the rest zeroed).
pub(crate) fn set_fixed(dst: &mut [c_char], value: &str, name: &str) -> Result<()> {
    let bytes = value.as_bytes();
    if bytes.len() >= dst.len() {
        return Err(Error::invalid_argument(format!(
            "{name} is too long: {} bytes, at most {} fit",
            bytes.len(),
            dst.len() - 1
        )));
    }
    if bytes.contains(&0) {
        return Err(Error::invalid_argument(format!("{name} contains a NUL character")));
    }
    dst.fill(0);
    for (d, b) in dst.iter_mut().zip(bytes) {
        *d = *b as c_char;
    }
    Ok(())
}

/// Reads a fixed array: up to the first NUL or the end of the array.
pub(crate) fn get_fixed(src: &[c_char]) -> String {
    let bytes: Vec<u8> = src.iter().map(|c| *c as u8).take_while(|b| *b != 0).collect();
    String::from_utf8_lossy(&bytes).into_owned()
}

pub(crate) fn non_empty(s: String) -> Option<String> {
    (!s.is_empty()).then_some(s)
}

/// A C string for a value passed by pointer; a NUL inside is `InvalidArgument`.
pub(crate) fn cstring(s: &str, what: &str) -> Result<CString> {
    CString::new(s).map_err(|_| Error::invalid_argument(format!("{what} contains a NUL byte")))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ErrorCode;

    fn arr<const N: usize>() -> [c_char; N] {
        [0x7f as c_char; N] // garbage, to see that set_fixed zeroes the rest
    }

    #[test]
    fn exact_fit_without_nul_is_rejected_one_byte_less_fits() {
        let mut a = arr::<8>();
        // 8 bytes would leave no room for the NUL terminator.
        let e = set_fixed(&mut a, "12345678", "f").unwrap_err();
        assert_eq!(e.code, ErrorCode::InvalidArgument);
        assert!(e.message.contains("at most 7"), "{e}");
        set_fixed(&mut a, "1234567", "f").unwrap();
        assert_eq!(get_fixed(&a), "1234567");
        assert_eq!(a[7], 0);
    }

    #[test]
    fn rest_is_zeroed_and_empty_is_empty() {
        let mut a = arr::<8>();
        set_fixed(&mut a, "ab", "f").unwrap();
        assert!(a[2..].iter().all(|c| *c == 0));
        set_fixed(&mut a, "", "f").unwrap();
        assert!(a.iter().all(|c| *c == 0));
        assert_eq!(get_fixed(&a), "");
    }

    #[test]
    fn multibyte_values_are_never_cut() {
        let mut a = arr::<8>();
        // 3 x U+00E9 (2 bytes) + 1 byte = 7: fits exactly.
        set_fixed(&mut a, "ééé!", "f").unwrap();
        assert_eq!(get_fixed(&a), "ééé!");
        // 4 x U+00E9 = 8 bytes: would have to be cut mid-character or dropped: rejected whole.
        assert!(set_fixed(&mut a, "éééé", "f").is_err());
        // The failed call left the previous value intact.
        assert_eq!(get_fixed(&a), "ééé!");
        // 3-byte and 4-byte characters at the boundary.
        let mut b = arr::<4>();
        set_fixed(&mut b, "€", "f").unwrap(); // 3 bytes + NUL
        assert!(set_fixed(&mut b, "😀", "f").is_err()); // 4 bytes + NUL does not fit
        let mut c = arr::<5>();
        set_fixed(&mut c, "😀", "f").unwrap();
        assert_eq!(get_fixed(&c), "😀");
    }

    #[test]
    fn embedded_nul_is_rejected() {
        let mut a = arr::<8>();
        let e = set_fixed(&mut a, "a\0b", "name").unwrap_err();
        assert_eq!(e.code, ErrorCode::InvalidArgument);
        assert!(e.message.contains("name") && e.message.contains("NUL"), "{e}");
    }

    #[test]
    fn read_is_bounded_without_terminator() {
        // No NUL anywhere: must stop at the end of the array, not run past it.
        let a: [c_char; 4] = [b'a' as c_char, b'b' as c_char, b'c' as c_char, b'd' as c_char];
        assert_eq!(get_fixed(&a), "abcd");
        // Stops at the first NUL even if bytes follow.
        let b: [c_char; 5] = [b'x' as c_char, 0, b'y' as c_char, 0, 0];
        assert_eq!(get_fixed(&b), "x");
    }

    #[test]
    fn invalid_utf8_is_repaired_on_read() {
        let a: [c_char; 6] = [b'o' as c_char, 0xff_u8 as c_char, b'k' as c_char, 0xc3_u8 as c_char, 0, 0];
        // 0xff is never valid; a lone 0xc3 lead byte at the end is truncated.
        assert_eq!(get_fixed(&a), "o\u{fffd}k\u{fffd}");
    }
}
