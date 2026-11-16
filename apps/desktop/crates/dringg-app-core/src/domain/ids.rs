use std::fmt;

/// Id of a live account in the engine (assigned increasingly by the core).
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct AccountId(pub i32);

/// Id of a call in the engine.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct CallId(pub i32);

/// An ephemeral SIP presence subscription, never reused within an engine lifetime.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct PresenceId(pub i32);

/// A UUID (identity of a saved account; also the secret-store key). No randomness here: see `platform::IdGenerator`.
#[derive(Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct Uuid(pub u128);

impl Uuid {
    /// Builds a version-4 UUID from 16 random bytes (sets the version and variant bits).
    pub fn from_random_bytes(b: [u8; 16]) -> Uuid {
        let mut v = u128::from_be_bytes(b);
        v &= !(0xF << 76);
        v |= 0x4 << 76;
        v &= !(0x3 << 62);
        v |= 0x2 << 62;
        Uuid(v)
    }

    /// Parses the hyphenated or plain 32-digit hex form (any case). Anything else is `None`.
    pub fn parse(s: &str) -> Option<Uuid> {
        let hex: String = if s.len() == 36 {
            let b = s.as_bytes();
            if [8, 13, 18, 23].iter().any(|&i| b[i] != b'-') {
                return None;
            }
            s.chars().filter(|c| *c != '-').collect()
        } else {
            s.to_string()
        };
        if hex.len() != 32 || !hex.bytes().all(|c| c.is_ascii_hexdigit()) {
            return None;
        }
        u128::from_str_radix(&hex, 16).ok().map(Uuid)
    }
}

impl fmt::Display for Uuid {
    /// Lowercase hyphenated form, as the core stores it.
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let h = format!("{:032x}", self.0);
        write!(f, "{}-{}-{}-{}-{}", &h[0..8], &h[8..12], &h[12..16], &h[16..20], &h[20..32])
    }
}

impl fmt::Debug for Uuid {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "Uuid({self})")
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn uuid_round_trip_and_version_bits() {
        let u = Uuid::from_random_bytes([0xff; 16]);
        let s = u.to_string();
        assert_eq!(s.len(), 36);
        assert_eq!(&s[14..15], "4", "version 4");
        assert!(matches!(&s[19..20], "8" | "9" | "a" | "b"), "RFC 4122 variant: {s}");
        assert_eq!(Uuid::parse(&s), Some(u));
        assert_eq!(Uuid::parse(&s.to_uppercase()), Some(u));
        assert_eq!(Uuid::parse(&s.replace('-', "")), Some(u));
        for bad in ["", "x", "1234", &s[..35], &format!("{s}0"), &s.replace('-', "_"), "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz"] {
            assert_eq!(Uuid::parse(bad), None, "{bad}");
        }
    }
}
