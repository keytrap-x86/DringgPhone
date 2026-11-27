import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, test, vi } from 'vitest';
vi.mock('@tauri-apps/api/core', () => ({ isTauri: () => true, invoke: vi.fn() }));
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn(async () => () => {}) }));
import { invoke } from '@tauri-apps/api/core';
import { app, emptySnapshot } from '../src/lib/app.svelte';
import type { Account, Call } from '../src/lib/types';
import Dial from '../src/features/Dial.svelte';
import Calls from '../src/features/Calls.svelte';
import History from '../src/features/History.svelte';
const account: Account = {
  id: '00000000-0000-4000-8000-000000000001',
  title: 'Test line',
  username: '1003',
  domain: 'pbx.test',
  displayName: 'Test line',
  authUsername: '',
  outboundProxy: '',
  transport: 'udp',
  srtp: 'off',
  expiry: '',
  allowInsecureSrtp: false,
  enabled: true,
  hasPassword: true,
  registration: 'Registered',
  error: null,
};
const call: Call = {
  id: 42,
  remote: 'sip:600@pbx.test',
  account: 'Test line',
  state: 'active',
  incoming: false,
  active: true,
  ended: false,
  held: false,
  muted: false,
  secure: true,
  codec: 'opus',
  duration: 20,
  reason: '',
  transfer: null,
  focused: true,
};
beforeEach(() => {
  app.snapshot = structuredClone(emptySnapshot);
  app.snapshot.preferences.language = 'en';
  app.snapshot.accounts = [structuredClone(account)];
  app.snapshot.engine = 'running';
  app.native = true;
  app.loading = false;
  app.error = null;
  vi.mocked(invoke)
    .mockReset()
    .mockImplementation(async () => JSON.parse(JSON.stringify(app.snapshot)));
});
test('dial sanitizes pasted telephone separators and sends the selected stable account UUID', async () => {
  render(Dial);
  const user = userEvent.setup();
  const input = screen.getByRole('textbox', { name: 'Number or SIP address' });
  await user.click(input);
  await user.paste('+33 (1) 23-45');
  await user.click(screen.getByRole('button', { name: 'Call', exact: true }));
  await waitFor(() =>
    expect(invoke).toHaveBeenCalledWith('dispatch', {
      action: { type: 'call', destination: '+3312345', accountId: account.id },
    }),
  );
  expect(app.view).toBe('calls');
});
test('focused-call keypad and typed digits send tones without placing another call', async () => {
  app.snapshot.calls = [structuredClone(call)];
  render(Dial);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '5', exact: true }));
  expect(invoke).toHaveBeenCalledWith('dispatch', {
    action: { type: 'dtmf', callId: 42, digits: '5' },
  });
  await user.click(screen.getByRole('textbox', { name: 'Number or SIP address' }));
  await user.keyboard('9');
  await waitFor(() =>
    expect(invoke).toHaveBeenCalledWith('dispatch', {
      action: { type: 'dtmf', callId: 42, digits: '9' },
    }),
  );
  expect(
    vi
      .mocked(invoke)
      .mock.calls.every(
        ([, args]) => (args as { action: { type: string } }).action.type !== 'call',
      ),
  ).toBe(true);
});
test('transfer stays open on native error and submits the exact focused call', async () => {
  app.snapshot.calls = [structuredClone(call)];
  render(Calls);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Transfer', exact: true }));
  await user.type(screen.getByRole('textbox', { name: 'Destination' }), 'sip:602@pbx.test');
  vi.mocked(invoke).mockRejectedValueOnce('Transfer unavailable');
  await user.click(
    within(screen.getByRole('dialog', { name: 'Transfer call' })).getByRole('button', {
      name: 'Transfer',
      exact: true,
    }),
  );
  await waitFor(() => expect(app.error).toBe('Transfer unavailable'));
  expect(screen.getByRole('dialog', { name: 'Transfer call' })).toBeTruthy();
  expect(invoke).toHaveBeenCalledWith('dispatch', {
    action: { type: 'transfer', callId: 42, destination: 'sip:602@pbx.test' },
  });
});
test('history callback uses the native history ID and clearing needs confirmation', async () => {
  app.snapshot.history = [
    {
      id: 7,
      remote: 'sip:600@pbx.test',
      account: 'Test line',
      accountId: account.id,
      incoming: false,
      missed: false,
      answered: true,
      duration: 30,
      timestamp: 1794823200,
      codec: 'opus',
      secure: true,
      reason: '',
      sipStatus: 200,
    },
  ];
  app.snapshot.historyTotal = 1;
  render(History);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Call back 600' }));
  expect(invoke).toHaveBeenCalledWith('dispatch', { action: { type: 'history_call', id: 7 } });
  await user.click(screen.getByRole('button', { name: 'Clear history', exact: true }));
  expect(screen.getByRole('dialog', { name: 'Clear history' })).toBeTruthy();
  expect(invoke).not.toHaveBeenCalledWith('dispatch', { action: { type: 'history_clear' } });
  await user.click(screen.getByRole('button', { name: 'Cancel', exact: true }));
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('native Copy preserves the complete SIP URI in its write-only clipboard command', async () => {
  const text = `sip:${'long-user'.repeat(12)}@pbx.test`;
  await app.copy(text);
  expect(invoke).toHaveBeenCalledWith('copy_address', { text });
});
