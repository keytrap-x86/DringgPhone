export interface Account {
  id: string;
  title: string;
  username: string;
  domain: string;
  displayName: string;
  authUsername: string;
  outboundProxy: string;
  transport: 'udp' | 'tcp' | 'tls';
  srtp: 'off' | 'optional' | 'mandatory';
  expiry: string;
  allowInsecureSrtp: boolean;
  enabled: boolean;
  hasPassword: boolean;
  registration: string;
  error: string | null;
}
export type AccountInput = Omit<
  Account,
  'id' | 'title' | 'hasPassword' | 'registration' | 'error'
> & { id: string | null; password: string };
export interface Call {
  id: number;
  remote: string;
  account: string;
  state: string;
  incoming: boolean;
  active: boolean;
  ended: boolean;
  held: boolean;
  muted: boolean;
  secure: boolean;
  codec: string;
  duration: number;
  reason: string;
  transfer: string | null;
  focused: boolean;
}
export interface HistoryEntry {
  displayName?: string;
  id: number;
  remote: string;
  account: string;
  accountId: string | null;
  incoming: boolean;
  missed: boolean;
  answered: boolean;
  duration: number;
  timestamp: number;
  codec: string;
  secure: boolean;
  reason: string;
  sipStatus: number;
}
export interface Contact {
  id: string;
  name: string;
  address: string;
  email: string;
  notes: string;
  presence: string;
}
export interface AudioChoice {
  id: string;
  label: string;
}
export type OwnAvailability = 'available' | 'busy' | 'away' | 'do_not_disturb';
export interface Preferences {
  ownAvailability: OwnAvailability;
  theme: 'system' | 'light' | 'dark';
  language: 'system' | 'en' | 'fr';
  incomingNotifications: boolean;
  missedNotifications: boolean;
  launchAtLogin: boolean;
  keepRunningInTray: boolean;
  showTrayIcon: boolean;
}
export interface Snapshot {
  engine: string;
  network: string;
  notificationAuthorization: string;
  tls: boolean;
  persistence: string;
  error: string | null;
  accounts: Account[];
  calls: Call[];
  history: HistoryEntry[];
  historyTotal: number;
  contacts: Contact[];
  inputChoices: AudioChoice[];
  outputChoices: AudioChoice[];
  input: string;
  output: string;
  audioNotices: string[];
  missed: number;
  preferences: Preferences;
  version: string;
  platform: string;
}
export type Action =
  | { type: 'availability'; availability: OwnAvailability }
  | { type: 'view'; view: string; query: string; active: boolean; accountId: string | null }
  | { type: 'call'; destination: string; accountId: string | null }
  | {
      type: 'answer' | 'hangup' | 'hold' | 'mute' | 'focus' | 'dismiss_call' | 'dismiss_transfer';
      callId: number;
    }
  | { type: 'transfer'; callId: number; destination: string }
  | { type: 'dtmf'; digits: string }
  | { type: 'save_account'; account: AccountInput }
  | { type: 'delete_account'; id: string }
  | { type: 'enable_account'; id: string; enabled: boolean }
  | {
      type:
        | 'history_more'
        | 'history_clear'
        | 'clear_missed'
        | 'dismiss_error'
        | 'refresh'
        | 'retry_engine';
    }
  | { type: 'history_delete' | 'history_call'; id: number }
  | { type: 'audio'; input: string; output: string }
  | { type: 'preferences'; preferences: Preferences }
  | { type: 'save_contact'; contact: Omit<Contact, 'presence'> & { id: string } }
  | { type: 'delete_contact'; id: string }
  | { type: 'contacts_import'; csv: string }
  | { type: 'quit' };
