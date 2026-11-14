//! Call links (`sip:`, `sips:`, `tel:`) from the command line or a forwarded second launch -> a dial request that only
//! PRE-FILLS the dial field. Nothing here dials: a link is untrusted input (any web page can open one), so the user
//! always presses Call, and the destination then goes through the dial rules (`presentation::dial`) and the core's own
//! validation like typed text.
//!
//! Pure logic, no OS calls. Verification: RUN (unit tests) on macOS and in the Linux container.
//!
//! What is kept: `sip[s]:user@host[:port]` (URI parameters `;…` and headers `?…` are dropped, a password in the user
//! part is dropped) and the number of `tel:` (visual separators removed by `dial::sanitise_paste`, parameters dropped).
//! Rejected: control characters (raw or percent-encoded), non-ASCII, letters in a telephone number, malformed
//! percent-encoding, hosts with characters outside `[A-Za-z0-9.-]` / an IPv6 literal, anything longer than
//! [`MAX_LINK_LEN`] (raw) or [`MAX_DIAL_LEN`] (result).

use dringg_app_core::presentation::dial;

/// Longest raw argument that is looked at.
pub const MAX_LINK_LEN: usize = 512;
/// Longest destination put into the dial field.
pub const MAX_DIAL_LEN: usize = 256;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum LinkScheme {
    Sip,
    Sips,
    Tel,
}

impl LinkScheme {
    pub const ALL: [LinkScheme; 3] = [LinkScheme::Sip, LinkScheme::Sips, LinkScheme::Tel];
    pub fn as_str(self) -> &'static str {
        match self {
            LinkScheme::Sip => "sip",
            LinkScheme::Sips => "sips",
            LinkScheme::Tel => "tel",
        }
    }
}

/// What a link asks for: put `destination` into the dial field and bring the window forward.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct DialRequest {
    pub scheme: LinkScheme,
    pub destination: String,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum LinkError {
    /// Not a `sip:`/`sips:`/`tel:` link (ignored silently).
    NotACallLink,
    TooLong,
    Malformed(&'static str),
}

/// True for arguments that look like a call link (the scheme only; `parse_call_link` decides the rest).
pub fn looks_like_call_link(arg: &str) -> bool {
    scheme_of(arg.trim_start()).is_some()
}

fn scheme_of(s: &str) -> Option<(LinkScheme, &str)> {
    let (scheme, rest) = s.split_once(':')?;
    let scheme = match scheme.to_ascii_lowercase().as_str() {
        "sip" => LinkScheme::Sip,
        "sips" => LinkScheme::Sips,
        "tel" => LinkScheme::Tel,
        _ => return None,
    };
    Some((scheme, rest))
}

/// The arguments of a launch that are call links (raw; at most `max`). Flags and anything else are skipped.
pub fn call_links_in<I: IntoIterator<Item = String>>(args: I, max: usize) -> Vec<String> {
    args.into_iter().filter(|a| looks_like_call_link(a)).take(max).collect()
}

/// Decodes `%XX`. Fails on bad escapes and on decoded bytes outside printable ASCII (CR, LF, NUL, non-ASCII...).
fn percent_decode(s: &str) -> Result<String, LinkError> {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' {
            let hex = b.get(i + 1..i + 3).ok_or(LinkError::Malformed("bad percent-encoding"))?;
            let hex = std::str::from_utf8(hex).map_err(|_| LinkError::Malformed("bad percent-encoding"))?;
            let v = u8::from_str_radix(hex, 16).map_err(|_| LinkError::Malformed("bad percent-encoding"))?;
            out.push(v);
            i += 3;
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    if out.iter().any(|c| !(0x20..0x7F).contains(c)) {
        return Err(LinkError::Malformed("encoded control or non-ASCII characters"));
    }
    String::from_utf8(out).map_err(|_| LinkError::Malformed("bad percent-encoding"))
}

fn valid_host(host: &str) -> bool {
    if host.is_empty() || host.len() > 253 {
        return false;
    }
    if let Some(v6) = host.strip_prefix('[').and_then(|h| h.strip_suffix(']')) {
        return v6.parse::<std::net::Ipv6Addr>().is_ok();
    }
    host.chars().all(|c| c.is_ascii_alphanumeric() || c == '.' || c == '-') && !host.starts_with('.') && !host.starts_with('-')
}

/// `host[:port]` -> validated, unchanged text.
fn valid_hostport(hp: &str) -> bool {
    if let Some(end) = hp.strip_prefix('[').and_then(|_| hp.find(']')) {
        let (host, rest) = hp.split_at(end + 1);
        return valid_host(host) && (rest.is_empty() || rest.strip_prefix(':').map(valid_port).unwrap_or(false));
    }
    match hp.rsplit_once(':') {
        Some((host, port)) => valid_host(host) && valid_port(port),
        None => valid_host(hp),
    }
}

fn valid_port(p: &str) -> bool {
    !p.is_empty() && p.len() <= 5 && p.chars().all(|c| c.is_ascii_digit()) && matches!(p.parse::<u32>(), Ok(1..=65535))
}

/// RFC 3261 `user` characters (unreserved + user-unreserved), plus `#` (decoded `%23`, a DTMF digit).
fn valid_user(u: &str) -> bool {
    !u.is_empty() && u.chars().all(|c| c.is_ascii_alphanumeric() || "-_.!~*'()&=+$,;?/#".contains(c))
}

fn parse_sip(scheme: LinkScheme, rest: &str) -> Result<String, LinkError> {
    let rest = rest.strip_prefix("//").unwrap_or(rest);
    // Headers (`?Subject=…&Call-Info=…`) are never applied: dropped before decoding.
    let rest = rest.split('?').next().unwrap_or("");
    let (userinfo, hostpart) = match rest.rsplit_once('@') {
        Some((u, h)) => (Some(u), h),
        None => (None, rest),
    };
    // URI parameters (`;transport=…`, `;maddr=…`) are dropped: the account decides transport and routing.
    let hostport = percent_decode(hostpart.split(';').next().unwrap_or(""))?;
    if !valid_hostport(&hostport) {
        return Err(LinkError::Malformed("invalid host"));
    }
    let user = match userinfo {
        Some(u) => {
            let u = percent_decode(u)?;
            // `user:password@` -> the password is dropped.
            let u = u.split(':').next().unwrap_or("").to_string();
            if !valid_user(&u) {
                return Err(LinkError::Malformed("invalid user part"));
            }
            Some(u)
        }
        None => None,
    };
    Ok(match user {
        Some(u) => format!("{}:{u}@{hostport}", scheme.as_str()),
        None => format!("{}:{hostport}", scheme.as_str()),
    })
}

fn parse_tel(rest: &str) -> Result<String, LinkError> {
    let rest = rest.strip_prefix("//").unwrap_or(rest);
    let number = percent_decode(rest.split(';').next().unwrap_or(""))?;
    if number.chars().any(|c| c.is_ascii_alphabetic()) {
        return Err(LinkError::Malformed("letters in a telephone number"));
    }
    if !number.chars().all(|c| matches!(c, '0'..='9' | '+' | '*' | '#' | '-' | '.' | '(' | ')' | ' ')) {
        return Err(LinkError::Malformed("invalid characters in a telephone number"));
    }
    if number.chars().skip(1).any(|c| c == '+') {
        return Err(LinkError::Malformed("'+' only at the start"));
    }
    let digits = dial::sanitise_paste(&number);
    if !digits.chars().any(|c| c.is_ascii_digit()) {
        return Err(LinkError::Malformed("no digits"));
    }
    Ok(digits)
}

/// Parses one argument. Only `Ok` results may be shown (pre-filled), never dialled automatically.
pub fn parse_call_link(raw: &str) -> Result<DialRequest, LinkError> {
    if raw.len() > MAX_LINK_LEN {
        return Err(if looks_like_call_link(raw) { LinkError::TooLong } else { LinkError::NotACallLink });
    }
    if raw.chars().any(|c| c.is_control()) {
        return Err(if looks_like_call_link(raw) { LinkError::Malformed("control characters") } else { LinkError::NotACallLink });
    }
    let (scheme, rest) = scheme_of(raw.trim()).ok_or(LinkError::NotACallLink)?;
    if !rest.is_ascii() {
        return Err(LinkError::Malformed("non-ASCII characters"));
    }
    let destination = match scheme {
        LinkScheme::Sip | LinkScheme::Sips => parse_sip(scheme, rest)?,
        LinkScheme::Tel => parse_tel(rest)?,
    };
    if destination.len() > MAX_DIAL_LEN {
        return Err(LinkError::TooLong);
    }
    // What the dial field would keep after a paste (it is already free of controls and separators).
    let destination = dial::destination(&destination);
    Ok(DialRequest { scheme, destination })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ok(raw: &str) -> String {
        parse_call_link(raw).unwrap_or_else(|e| panic!("{raw:?}: {e:?}")).destination
    }
    fn bad(raw: &str) -> LinkError {
        parse_call_link(raw).expect_err(raw)
    }

    #[test]
    fn accepted_links_table() {
        let rows = [
            ("sip:alice@example.com", "sip:alice@example.com"),
            ("SIP:alice@example.com", "sip:alice@example.com"),
            ("sips:alice@example.com:5061", "sips:alice@example.com:5061"),
            ("sip:600@pbx.local", "sip:600@pbx.local"),
            ("sip:example.com", "sip:example.com"),
            ("sip://alice@example.com", "sip:alice@example.com"),
            ("sip:alice@[2001:db8::1]:5060", "sip:alice@[2001:db8::1]:5060"),
            ("sip:alice:secret@example.com", "sip:alice@example.com"),
            ("sip:alice@example.com;transport=tcp", "sip:alice@example.com"),
            ("sip:alice@example.com?Subject=hi&Priority=urgent", "sip:alice@example.com"),
            ("sip:%2B4930123@example.com", "sip:+4930123@example.com"),
            ("sip:+1-555;phone-context=x@example.com", "sip:+1-555;phone-context=x@example.com"),
            ("tel:+1-555-123-4567", "+15551234567"),
            ("tel:+49 (30) 1234.5678", "+493012345678"),
            ("tel:%2B4930123", "+4930123"),
            ("tel:600;phone-context=example.com", "600"),
            ("tel:*21#", "*21#"),
            ("  tel:600  ", "600"),
        ];
        for (raw, want) in rows {
            assert_eq!(ok(raw), want, "{raw}");
        }
        assert_eq!(parse_call_link("tel:600").unwrap().scheme, LinkScheme::Tel);
        assert_eq!(parse_call_link("sips:a@b").unwrap().scheme, LinkScheme::Sips);
    }

    #[test]
    fn hostile_links_table() {
        use LinkError::*;
        let long = format!("sip:{}@example.com", "a".repeat(600));
        let long_result = format!("sip:{}@example.com", "a".repeat(300));
        let rows: Vec<(&str, LinkError)> = vec![
            ("https://example.com", NotACallLink),
            ("--trace", NotACallLink),
            ("", NotACallLink),
            ("sip:alice@example.com\r\nVia: evil", Malformed("control characters")),
            ("sip:alice\u{7}@example.com", Malformed("control characters")),
            ("sip:alice%0D%0AVia:%20x@example.com", Malformed("encoded control or non-ASCII characters")),
            ("sip:alice@example.com%0d%0a", Malformed("encoded control or non-ASCII characters")),
            ("sip:alice%00@example.com", Malformed("encoded control or non-ASCII characters")),
            ("sip:al%ZZice@example.com", Malformed("bad percent-encoding")),
            ("sip:alice@example.com%", Malformed("bad percent-encoding")),
            ("sip:älice@example.com", Malformed("non-ASCII characters")),
            ("sip:alice@exämple.com", Malformed("non-ASCII characters")),
            ("sip:alice@\u{202E}moc.elpmaxe", Malformed("non-ASCII characters")),
            ("sip:alice@%C3%A4.com", Malformed("encoded control or non-ASCII characters")),
            ("sip:alice@exa mple.com", Malformed("invalid host")),
            ("sip:alice@example.com:0", Malformed("invalid host")),
            ("sip:alice@example.com:99999", Malformed("invalid host")),
            ("sip:alice@[not-v6]", Malformed("invalid host")),
            ("sip:", Malformed("invalid host")),
            ("sip:@example.com", Malformed("invalid user part")),
            ("sip:a<b>@example.com", Malformed("invalid user part")),
            ("tel:1-800-FLOWERS", Malformed("letters in a telephone number")),
            ("tel:abc", Malformed("letters in a telephone number")),
            ("tel:12+34", Malformed("'+' only at the start")),
            ("tel:---", Malformed("no digits")),
            ("tel:600<script>", Malformed("letters in a telephone number")),
            ("tel:600<>&", Malformed("invalid characters in a telephone number")),
            ("tel:%0A600", Malformed("encoded control or non-ASCII characters")),
        ];
        for (raw, want) in rows {
            assert_eq!(bad(raw), want, "{raw:?}");
        }
        assert_eq!(bad(&long), TooLong);
        assert_eq!(bad(&long_result), TooLong, "the result is limited too");
        assert_eq!(bad(&"x".repeat(1000)), NotACallLink);
    }

    #[test]
    fn links_are_picked_from_arguments() {
        let args = ["--trace", "tel:600", "sip:a@b", "SIPS:c@d", "file.txt", "tel:1", "tel:2"].map(String::from);
        assert_eq!(call_links_in(args.clone(), 3), ["tel:600", "sip:a@b", "SIPS:c@d"]);
        assert_eq!(call_links_in(args, 10).len(), 5);
    }

    #[test]
    fn results_never_contain_controls_or_spaces() {
        for raw in ["tel:+1 555 1234", "sip:%20alice@x", "sip:alice@x?%0d%0a"] {
            if let Ok(r) = parse_call_link(raw) {
                assert!(!r.destination.chars().any(|c| c.is_control() || c == ' '), "{raw:?} -> {:?}", r.destination);
            }
        }
    }
}
