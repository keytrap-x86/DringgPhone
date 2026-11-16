import { mockIPC, mockWindows } from '@tauri-apps/api/mocks';
import type { Action, Snapshot } from '../src/lib/types';
let snapshot: Snapshot = {
  engine: 'Ready',
  network: 'Online',
  notificationAuthorization: 'authorized',
  tls: true,
  persistence: 'Test database in memory',
  error: null,
  accounts: [],
  calls: [],
  history: [],
  historyTotal: 0,
  contacts: [],
  inputChoices: [
    { id: 'default', label: 'System default (MacBook Pro Microphone)' },
    { id: 'usb-input', label: 'Focusrite Scarlett USB Microphone' },
  ],
  outputChoices: [
    { id: 'default', label: 'System default (MacBook Pro Speakers)' },
    { id: 'usb-output', label: 'Focusrite Scarlett USB Speakers' },
  ],
  input: 'default',
  output: 'default',
  audioNotices: [],
  missed: 0,
  preferences: {
    ownAvailability: 'available',
    theme: 'system',
    language: 'en',
    incomingNotifications: true,
    missedNotifications: true,
    launchAtLogin: false,
    keepRunningInTray: true,
    showTrayIcon: true,
  },
  version: '0.1.0',
  platform: 'test',
};
const presenceFixture = new URL(location.href).searchParams.get('presence');
if (presenceFixture) {
  snapshot.contacts = ['unknown', 'available', 'busy', 'away', 'offline'].map(
    (presence, index) => ({
      id: `presence-${presence}`,
      name: `Contact ${presence}`,
      address: `sip:${600 + index}@example.invalid`,
      email: '',
      notes: '',
      presence,
    }),
  );
  if (presenceFixture === 'connected') {
    snapshot.engine = 'running';
    snapshot.network = 'online';
    snapshot.accounts = [
      {
        id: 'presence-account',
        title: 'Presence test',
        username: '1001',
        domain: 'example.invalid',
        displayName: 'Presence test',
        authUsername: '',
        outboundProxy: '',
        transport: 'udp',
        srtp: 'off',
        expiry: '',
        allowInsecureSrtp: false,
        enabled: true,
        hasPassword: false,
        registration: 'registered',
        error: null,
      },
    ];
  }
}
Object.assign(globalThis, { isTauri: true });
mockWindows('main');
mockIPC(
  (command, args) => {
    if (command === 'snapshot') return structuredClone(snapshot);
    if (command === 'dispatch') {
      const action = args?.action as Action;
      if (action.type === 'preferences') snapshot.preferences = action.preferences;
      if (action.type === 'availability')
        snapshot.preferences.ownAvailability = action.availability;
      if (action.type === 'audio') {
        snapshot.input = action.input;
        snapshot.output = action.output;
      }
      if (action.type === 'save_contact')
        snapshot.contacts = [
          ...snapshot.contacts.filter((c) => c.id !== action.contact.id),
          { ...action.contact, id: action.contact.id || 'test-contact', presence: 'Unknown' },
        ];
      if (action.type === 'delete_contact')
        snapshot.contacts = snapshot.contacts.filter((c) => c.id !== action.id);
      if (action.type === 'save_account') {
        const { password, ...account } = action.account;
        snapshot.accounts = [
          {
            ...account,
            id: 'test-account',
            title: account.displayName || account.username,
            hasPassword: Boolean(password),
            registration: 'Unregistered',
            error: null,
          },
        ];
      }
      return structuredClone(snapshot);
    }
    return null;
  },
  { shouldMockEvents: true },
);
await import('../src/main');
