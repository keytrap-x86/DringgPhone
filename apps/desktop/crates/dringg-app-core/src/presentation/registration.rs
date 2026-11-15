//! Registration pill and the secondary notice under it. Ported from `StatePresentation.swift` (registration part)
//! and `RegistrationNotice.swift`. Core retry policy (dringg.h, `dg_reg_state`): 401, 407 and 403 are never retried
//! automatically; everything else is.

use super::state_view::{Icon, StateIcon, StatePresentation};
use crate::design::color;
use crate::domain::RegistrationState;
use crate::i18n::{t, Msg};
use crate::tr;
use crate::platform::NetworkStatus;

pub fn registration_presentation(state: RegistrationState, sip_status: i32, reason: &str, network: NetworkStatus) -> StatePresentation {
    // No usable network: a bare "Failed" or a stale "Registered" would mislead. `Unregistered` (user turned it off) stays.
    if network == NetworkStatus::Offline && state != RegistrationState::Unregistered {
        return StatePresentation::new(color::STATE_WARN, StateIcon::Static(Icon::WifiOff), t(Msg::NoNetwork), Some(t(Msg::NoNetworkConnection)));
    }
    let reason = &super::text::sanitize(reason, 120); // remote text: untrusted
    let detail = if sip_status > 0 {
        Some(format!("SIP {sip_status}{}", if reason.is_empty() { String::new() } else { format!(" {reason}") }))
    } else if reason.is_empty() {
        None
    } else {
        Some(reason.to_string())
    };
    match state {
        RegistrationState::Registered => StatePresentation::new(color::STATE_OK, StateIcon::Static(Icon::CheckCircleFilled), t(Msg::Registered), detail),
        RegistrationState::InProgress => StatePresentation::new(color::STATE_WARN, StateIcon::Spinner, t(Msg::Registering), detail),
        RegistrationState::Failed => {
            let text = if sip_status > 0 { tr!(Msg::CallFailedStatus, status = sip_status) } else { t(Msg::Failed) };
            StatePresentation::new(color::STATE_ERROR, StateIcon::Static(Icon::WarningFilled), text, detail)
        }
        RegistrationState::Unregistered => StatePresentation::new(color::STATE_ENDED, StateIcon::Static(Icon::PhoneDownFilled), t(Msg::NotRegistered), detail),
        RegistrationState::Unknown(_) => StatePresentation::new(color::STATE_ENDED, StateIcon::Static(Icon::QuestionCircle), t(Msg::Unknown), detail),
    }
}

/// Why a call ended with the core's media-liveness guard: after a network change the call got no audio for 15 s.
pub struct CallEndReason;

impl CallEndReason {
    /// The reason text the core uses (`kMediaLostReason` in core/src/engine.cpp), with SIP status 408.
    pub const MEDIA_LOST_REASON: &'static str = "no media after network change";

    pub fn is_connection_lost(sip_status: i32, reason: &str) -> bool {
        sip_status == 408 && reason.trim().to_lowercase() == Self::MEDIA_LOST_REASON
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum NoticeAction {
    /// Open Settings > Accounts on this account.
    Edit,
    /// `set_registered(true)`.
    TryAgain,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NoticeKind {
    Offline,
    Rejected,
    WillRetry,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct RegistrationNotice {
    pub kind: NoticeKind,
    pub text: String,
    pub actions: Vec<NoticeAction>,
}

impl RegistrationNotice {
    pub fn offline_text() -> String {
        t(Msg::NoNetworkConnection)
    }
    pub fn rejected_text() -> String {
        t(Msg::SignInRejected)
    }

    pub fn is_auth_rejection(sip_status: i32) -> bool {
        matches!(sip_status, 401 | 403 | 407)
    }

    /// `None` when there is nothing to add. The offline state takes precedence over any failure text; an account the user
    /// switched off (`Unregistered`) never gets a notice. `reason` is remote text: sanitised here.
    pub fn make(state: RegistrationState, sip_status: i32, reason: &str, network: NetworkStatus) -> Option<RegistrationNotice> {
        if network == NetworkStatus::Offline {
            return (state != RegistrationState::Unregistered).then(|| RegistrationNotice {
                kind: NoticeKind::Offline,
                text: Self::offline_text(),
                actions: vec![],
            });
        }
        if state != RegistrationState::Failed {
            return None;
        }
        if Self::is_auth_rejection(sip_status) {
            return Some(RegistrationNotice {
                kind: NoticeKind::Rejected,
                text: Self::rejected_text(),
                actions: vec![NoticeAction::Edit, NoticeAction::TryAgain],
            });
        }
        let r = super::text::sanitize(reason.trim(), 80);
        let what = if sip_status > 0 {
            format!("SIP {sip_status}{}", if r.is_empty() { String::new() } else { format!(" {r}") })
        } else if r.is_empty() {
            t(Msg::CouldNotReachServer)
        } else {
            let mut cs = r.chars();
            let first: String = cs.next().map(|c| c.to_uppercase().collect()).unwrap_or_default();
            format!("{first}{}", cs.as_str())
        };
        Some(RegistrationNotice { kind: NoticeKind::WillRetry, text: tr!(Msg::WillRetryAutomatically, what = what), actions: vec![] })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use RegistrationState::*;

    // From PresentationTests.testRegistrationPill.
    #[test]
    fn registration_pill() {
        let on = NetworkStatus::Online;
        let f = registration_presentation(Failed, 403, "Forbidden", on);
        assert_eq!((f.text.as_str(), f.detail.as_deref()), ("Failed: 403", Some("SIP 403 Forbidden")));
        assert_eq!(registration_presentation(InProgress, 0, "", on).text, "Registering\u{2026}");
        assert_eq!(registration_presentation(Registered, 200, "OK", on).color, color::STATE_OK);
        assert_eq!(registration_presentation(Failed, 0, "", on).text, "Failed");
        assert_eq!(registration_presentation(Unregistered, 0, "", on).text, "Not registered");
        assert_eq!(registration_presentation(Unknown(42), 0, "x", on).detail.as_deref(), Some("x"));
    }

    // From NetworkTests.testPillWhileOffline.
    #[test]
    fn pill_while_offline() {
        let off = NetworkStatus::Offline;
        for s in [Registered, InProgress, Failed, Unknown(9)] {
            let p = registration_presentation(s, 403, "x", off);
            assert_eq!(p.text, "No network");
            assert_eq!(p.color, color::STATE_WARN);
        }
        assert_eq!(registration_presentation(Unregistered, 0, "", off).text, "Not registered", "user turned it off: stays");
    }

    // From NetworkTests.testAuthRejectionsAreNotPromisedARetry / testOtherFailuresRetryAutomatically.
    #[test]
    fn auth_rejections_are_not_promised_a_retry() {
        for st in [401, 403, 407] {
            let n = RegistrationNotice::make(Failed, st, "Forbidden", NetworkStatus::Online).unwrap();
            assert_eq!(n.kind, NoticeKind::Rejected);
            assert_eq!(n.text, "Sign-in rejected \u{2014} check the username and password");
            assert!(!n.text.contains("retry"));
            assert_eq!(n.actions, vec![NoticeAction::Edit, NoticeAction::TryAgain]);
        }
    }

    #[test]
    fn other_failures_retry_automatically() {
        let on = NetworkStatus::Online;
        let n = RegistrationNotice::make(Failed, 503, "Service Unavailable", on).unwrap();
        assert_eq!(n.kind, NoticeKind::WillRetry);
        assert_eq!(n.text, "SIP 503 Service Unavailable \u{2014} will retry automatically");
        assert!(n.actions.is_empty());
        assert_eq!(RegistrationNotice::make(Failed, 408, "", on).unwrap().text, "SIP 408 \u{2014} will retry automatically");
        assert_eq!(RegistrationNotice::make(Failed, 0, "", on).unwrap().text, "Could not reach the server \u{2014} will retry automatically");
        assert_eq!(RegistrationNotice::make(Failed, 0, "dns lookup failed", on).unwrap().text, "Dns lookup failed \u{2014} will retry automatically");
    }

    // From NetworkTests.testOfflineTakesPrecedence / testNoNoticeWhenHealthy.
    #[test]
    fn offline_takes_precedence_and_healthy_has_no_notice() {
        let off = NetworkStatus::Offline;
        for st in [Failed, Registered, InProgress] {
            let n = RegistrationNotice::make(st, 403, "", off).unwrap();
            assert_eq!((n.kind, n.text.as_str(), n.actions.len()), (NoticeKind::Offline, "No network connection", 0));
        }
        assert_eq!(RegistrationNotice::make(Unregistered, 0, "", off), None);
        let on = NetworkStatus::Online;
        for st in [Registered, InProgress, Unregistered, Unknown(3)] {
            assert_eq!(RegistrationNotice::make(st, 0, "", on), None, "{st:?}");
        }
    }

    #[test]
    fn hostile_reason_is_sanitised() {
        let n = RegistrationNotice::make(Failed, 500, "bad\u{202E}\nthing", NetworkStatus::Online).unwrap();
        assert_eq!(n.text, "SIP 500 bad thing \u{2014} will retry automatically");
    }
}
