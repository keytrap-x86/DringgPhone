//! Explicit, password-free IPC boundary. Input passwords never implement Debug/Serialize.
use serde::{Deserialize, Serialize};

#[derive(Clone, Copy, Debug, Default, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum OwnAvailability {
    #[default]
    Available,
    Busy,
    Away,
    DoNotDisturb,
}

#[derive(Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Preferences {
    #[serde(default)]
    pub own_availability: OwnAvailability,
    pub theme: String,
    pub language: String,
    pub incoming_notifications: bool,
    pub missed_notifications: bool,
    pub launch_at_login: bool,
    #[serde(default = "yes")]
    pub keep_running_in_tray: bool,
    #[serde(default = "yes")]
    pub show_tray_icon: bool,
}
fn yes() -> bool {
    true
}
impl Default for Preferences {
    fn default() -> Self {
        Self {
            own_availability: OwnAvailability::Available,
            theme: "system".into(),
            language: "system".into(),
            incoming_notifications: true,
            missed_notifications: true,
            launch_at_login: false,
            keep_running_in_tray: true,
            show_tray_icon: true,
        }
    }
}
#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Account {
    pub id: String,
    pub title: String,
    pub username: String,
    pub domain: String,
    pub display_name: String,
    pub auth_username: String,
    pub outbound_proxy: String,
    pub transport: String,
    pub srtp: String,
    pub expiry: String,
    pub allow_insecure_srtp: bool,
    pub enabled: bool,
    pub has_password: bool,
    pub registration: String,
    pub error: Option<String>,
}
#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AccountInput {
    pub id: Option<String>,
    pub username: String,
    pub domain: String,
    pub display_name: String,
    pub auth_username: String,
    pub outbound_proxy: String,
    pub transport: String,
    pub srtp: String,
    pub expiry: String,
    pub allow_insecure_srtp: bool,
    pub enabled: bool,
    pub password: String,
}
#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Call {
    pub id: i32,
    pub remote: String,
    pub account: String,
    pub state: String,
    pub status: String,
    pub incoming: bool,
    pub active: bool,
    pub ended: bool,
    pub held: bool,
    pub muted: bool,
    pub secure: bool,
    pub codec: String,
    pub duration: f64,
    pub reason: String,
    pub transfer: Option<String>,
    pub focused: bool,
    pub can_mute: bool,
    pub can_hold: bool,
    pub can_transfer: bool,
    pub can_dtmf: bool,
    pub transfer_pending: bool,
    pub consultation: Option<Consultation>,
}
#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Consultation {
    pub call_id: i32,
    pub phase: String,
    pub destination: String,
}
#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct HistoryEntry {
    pub id: i64,
    pub remote: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub display_name: Option<String>,
    pub account: String,
    pub account_id: Option<String>,
    pub incoming: bool,
    pub missed: bool,
    pub answered: bool,
    pub duration: f64,
    pub timestamp: i64,
    pub codec: String,
    pub secure: bool,
    pub reason: String,
    pub sip_status: i32,
}
#[derive(Clone, Serialize)]
pub struct Contact {
    pub id: String,
    pub name: String,
    pub address: String,
    pub email: String,
    pub notes: String,
    pub presence: String,
}
#[derive(Deserialize)]
pub struct ContactInput {
    pub id: String,
    pub name: String,
    pub address: String,
    pub email: String,
    pub notes: String,
}
#[derive(Clone, Serialize)]
pub struct AudioChoice {
    pub id: String,
    pub label: String,
}
#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Snapshot {
    pub engine: String,
    pub network: String,
    pub tls: bool,
    pub persistence: String,
    pub notification_authorization: String,
    pub error: Option<String>,
    pub accounts: Vec<Account>,
    pub calls: Vec<Call>,
    pub history: Vec<HistoryEntry>,
    pub history_total: usize,
    pub contacts: Vec<Contact>,
    pub input_choices: Vec<AudioChoice>,
    pub output_choices: Vec<AudioChoice>,
    pub input: String,
    pub output: String,
    pub audio_notices: Vec<String>,
    pub missed: usize,
    pub preferences: Preferences,
    pub version: String,
    pub platform: String,
}
#[derive(Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum Action {
    Availability {
        availability: OwnAvailability,
    },
    Call {
        destination: String,
        #[serde(rename = "accountId")]
        account_id: Option<String>,
    },
    Answer {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    Hangup {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    Hold {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    Mute {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    Focus {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    DismissCall {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    DismissTransfer {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    Transfer {
        #[serde(rename = "callId")]
        call_id: i32,
        destination: String,
    },
    Dtmf {
        #[serde(rename = "callId")]
        call_id: Option<i32>,
        digits: String,
    },
    BeginSupervisedTransfer {
        #[serde(rename = "callId")]
        call_id: i32,
        destination: String,
    },
    CompleteSupervisedTransfer {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    CancelSupervisedTransfer {
        #[serde(rename = "callId")]
        call_id: i32,
    },
    SaveAccount {
        account: AccountInput,
    },
    DeleteAccount {
        id: String,
    },
    EnableAccount {
        id: String,
        enabled: bool,
    },
    HistoryMore,
    HistoryClear,
    ClearMissed,
    DismissError,
    Refresh,
    RetryEngine,
    HistoryDelete {
        id: i64,
    },
    HistoryCall {
        id: i64,
    },
    Audio {
        input: String,
        output: String,
    },
    Preferences {
        preferences: Preferences,
    },
    SaveContact {
        contact: ContactInput,
    },
    DeleteContact {
        id: String,
    },
    ContactsImport {
        csv: String,
    },
    View {
        view: String,
        query: String,
        active: bool,
        #[serde(rename = "accountId")]
        account_id: Option<String>,
    },
    Quit,
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn frontend_action_contract_decodes_every_intent() {
        let samples = [
            r#"{"type":"availability","availability":"do_not_disturb"}"#,
            r#"{"type":"call","destination":"600","accountId":null}"#,
            r#"{"type":"answer","callId":1}"#,
            r#"{"type":"hangup","callId":1}"#,
            r#"{"type":"hold","callId":1}"#,
            r#"{"type":"mute","callId":1}"#,
            r#"{"type":"focus","callId":1}"#,
            r#"{"type":"dismiss_call","callId":1}"#,
            r#"{"type":"dismiss_transfer","callId":1}"#,
            r#"{"type":"transfer","callId":1,"destination":"601"}"#,
            r#"{"type":"dtmf","digits":"1#"}"#,
            r#"{"type":"dtmf","callId":1,"digits":"1#"}"#,
            r#"{"type":"begin_supervised_transfer","callId":1,"destination":"601"}"#,
            r#"{"type":"complete_supervised_transfer","callId":1}"#,
            r#"{"type":"cancel_supervised_transfer","callId":1}"#,
            r#"{"type":"save_account","account":{"id":null,"username":"1001","domain":"pbx.example","displayName":"Alice","authUsername":"auth","outboundProxy":"proxy.example","transport":"tls","srtp":"mandatory","expiry":"300","allowInsecureSrtp":false,"enabled":true,"password":"input-only"}}"#,
            r#"{"type":"delete_account","id":"a"}"#,
            r#"{"type":"enable_account","id":"a","enabled":true}"#,
            r#"{"type":"history_more"}"#,
            r#"{"type":"history_clear"}"#,
            r#"{"type":"clear_missed"}"#,
            r#"{"type":"dismiss_error"}"#,
            r#"{"type":"refresh"}"#,
            r#"{"type":"retry_engine"}"#,
            r#"{"type":"history_delete","id":1}"#,
            r#"{"type":"history_call","id":1}"#,
            r#"{"type":"audio","input":"default","output":"default"}"#,
            r#"{"type":"preferences","preferences":{"theme":"system","language":"fr","incomingNotifications":true,"missedNotifications":true,"launchAtLogin":false}}"#,
            r#"{"type":"save_contact","contact":{"id":"","name":"Alice","address":"600","email":"","notes":""}}"#,
            r#"{"type":"delete_contact","id":"a"}"#,
            r#"{"type":"contacts_import","csv":"name,address\nAlice,600"}"#,
            r#"{"type":"view","view":"contacts","query":"Alice","active":true,"accountId":null}"#,
            r#"{"type":"quit"}"#,
        ];
        for text in samples {
            assert!(serde_json::from_str::<Action>(text).is_ok(), "{text}");
        }
    }
    #[test]
    fn availability_contract_is_validated_and_old_preferences_remain_compatible() {
        for value in ["available", "busy", "away", "do_not_disturb"] {
            let json = format!(r#"{{"type":"availability","availability":"{value}"}}"#);
            assert!(serde_json::from_str::<Action>(&json).is_ok());
        }
        assert!(serde_json::from_str::<Action>(
            r#"{"type":"availability","availability":"offline"}"#
        )
        .is_err());
        let old = r#"{"theme":"system","language":"en","incomingNotifications":true,"missedNotifications":true,"launchAtLogin":false}"#;
        let mut preferences: Preferences = serde_json::from_str(old).unwrap();
        assert_eq!(preferences.own_availability, OwnAvailability::Available);
        preferences.own_availability = OwnAvailability::DoNotDisturb;
        let restored: Preferences =
            serde_json::from_str(&serde_json::to_string(&preferences).unwrap()).unwrap();
        assert_eq!(restored.own_availability, OwnAvailability::DoNotDisturb);
    }
    #[test]
    fn account_snapshot_contains_no_input_password() {
        let account = Account {
            id: "a".into(),
            title: "Alice".into(),
            username: "1001".into(),
            domain: "pbx.example".into(),
            display_name: "Alice".into(),
            auth_username: "".into(),
            outbound_proxy: "".into(),
            transport: "tls".into(),
            srtp: "mandatory".into(),
            expiry: "".into(),
            allow_insecure_srtp: false,
            enabled: true,
            has_password: true,
            registration: "Registered".into(),
            error: None,
        };
        let json = serde_json::to_value(account).unwrap();
        assert!(json.get("password").is_none());
        assert_eq!(json["hasPassword"], true);
        assert_eq!(json["authUsername"], "");
        assert_eq!(json["allowInsecureSrtp"], false);
    }
}
