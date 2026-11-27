import { mockIPC, mockWindows } from '@tauri-apps/api/mocks';
import type { Action, Snapshot, HostedView } from '../src/lib/types';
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
const query = new URL(location.href).searchParams;
if (query.has('calls')) {
  const incoming = query.get('calls') === 'incoming';
  snapshot.calls = [
    {
      id: 42,
      remote: 'sip:600@example.invalid',
      account: 'Office line',
      state: incoming ? 'incoming' : 'active',
      incoming,
      active: !incoming,
      ended: false,
      held: false,
      muted: false,
      secure: true,
      codec: 'opus',
      duration: 125,
      reason: '',
      transfer: null,
      focused: true,
      canMute: !incoming,
      canHold: !incoming,
      canDtmf: !incoming,
      canTransfer: !incoming,
      transferPending: false,
      consultation: null,
    },
  ];
  snapshot.contacts = [
    {
      id: 'alice',
      name: 'Alice Martin',
      address: 'sip:602@example.invalid',
      email: '',
      notes: '',
      presence: 'available',
    },
  ];
}
if (query.get('language') === 'fr') snapshot.preferences.language = 'fr';
if (query.get('theme') === 'dark') snapshot.preferences.theme = 'dark';
else if (query.get('theme') === 'light') snapshot.preferences.theme = 'light';
const hostedFixture = new URL(location.href).searchParams.has('hosted');
const hosted: HostedView = {
  enrolled: hostedFixture,
  connected: hostedFixture,
  installationId: 'ins_fixture_pc',
  links: [],
  error: null,
  observation: hostedFixture
    ? {
        revision: 3,
        lease_seconds: 15,
        devices: [],
        accounts: [
          {
            account_id: 'acc_fixture',
            label: 'Office calling',
            master: { installation_id: 'ins_fixture_pc', kind: 'desktop', name: 'Studio computer' },
          },
        ],
      }
    : null,
};
if (['switch', 'unknown', 'long'].includes(query.get('hosted') ?? '')) {
  snapshot.accounts = [
    {
      id: '00000000-0000-4000-8000-000000000001',
      title: 'Office calling',
      username: '1001',
      domain: 'example.invalid',
      displayName: '',
      authUsername: '',
      outboundProxy: '',
      transport: 'tls',
      srtp: 'mandatory',
      expiry: '',
      allowInsecureSrtp: false,
      enabled: true,
      hasPassword: true,
      registration: 'registered',
      error: null,
    },
  ];
  hosted.installationId = 'ins_here';
  hosted.links = [
    {
      id: 'acc_fixture',
      client_account_id: snapshot.accounts[0].id,
      label: 'Office calling',
      mode: 'gateway',
    },
  ];
}
if (query.get('hosted') === 'unknown') {
  hosted.connected = false;
  hosted.observation = null;
}
if (query.get('hosted') === 'long') {
  hosted.observation!.accounts[0].master!.name = 'Ordinateur du studio · '.repeat(8);
}
Object.assign(globalThis, { isTauri: true });
mockWindows('main');
mockIPC(
  (command, args) => {
    if (command === 'hosted_state') return structuredClone(hosted);
    if (command === 'hosted_refresh') return undefined;
    if (command === 'hosted_select_master') {
      hosted.observation!.revision++;
      hosted.observation!.accounts[0].master =
        args?.mode === 'this_device'
          ? { installation_id: 'ins_here', kind: 'desktop', name: 'This device' }
          : { installation_id: 'ins_fixture_pc', kind: 'desktop', name: 'Studio computer' };
      return structuredClone(hosted);
    }
    if (command === 'snapshot') return structuredClone(snapshot);
    if (command === 'dispatch') {
      const action = args?.action as Action;
      if ('callId' in action) {
        const call = snapshot.calls.find((call) => call.id === action.callId);
        if (call) {
          if (action.type === 'mute') call.muted = !call.muted;
          if (action.type === 'hold') {
            call.held = !call.held;
            call.canDtmf = !call.held;
            call.canTransfer = !call.held;
            call.canMute = !call.held;
          }
          if (action.type === 'answer') {
            call.active = true;
            call.state = 'active';
            call.canMute = call.canHold = call.canDtmf = call.canTransfer = true;
          }
          if (action.type === 'begin_supervised_transfer') {
            call.held = true;
            call.canHold = call.canMute = call.canDtmf = call.canTransfer = false;
            call.consultation = { callId: 43, destination: action.destination, phase: 'ready' };
          }
          if (action.type === 'cancel_supervised_transfer') {
            call.held = false;
            call.canHold = call.canMute = call.canDtmf = call.canTransfer = true;
            call.consultation = null;
          }
          if (action.type === 'hangup' || action.type === 'complete_supervised_transfer') {
            call.ended = true;
            call.active = false;
            call.state = 'ended';
            call.consultation = null;
          }
          if (action.type === 'dismiss_call')
            snapshot.calls = snapshot.calls.filter((c) => c.id !== call.id);
        }
      }
      if (action.type === 'quit') document.documentElement.dataset.quitRequested = 'true';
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
