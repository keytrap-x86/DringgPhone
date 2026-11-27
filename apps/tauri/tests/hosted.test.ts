import { render, screen, waitFor } from '@testing-library/svelte';
import { createAgent } from '@ui-sdk/svelte/agent';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { tick } from 'svelte';
vi.mock('@tauri-apps/api/core', () => ({ isTauri: () => true, invoke: vi.fn() }));
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn(async () => () => {}) }));
import { invoke } from '@tauri-apps/api/core';
import { app, emptySnapshot } from '../src/lib/app.svelte';
import HostedDevices from '../src/features/HostedDevices.svelte';
import Dial from '../src/features/Dial.svelte';
const agent = createAgent();
afterEach(() => app.dispose());
beforeEach(() => {
  app.snapshot = structuredClone(emptySnapshot);
  app.snapshot.preferences.language = 'en';
  app.hosted = {
    enrolled: false,
    connected: false,
    installationId: null,
    observation: null,
    error: null,
    links: [],
  };
  app.error = null;
  app.hostedActionError = null;
  vi.mocked(invoke).mockReset();
});
function connectedDial() {
  const id = '00000000-0000-4000-8000-000000000001';
  app.snapshot.accounts = [
    {
      id,
      title: 'Office',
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
  app.hosted = {
    enrolled: true,
    connected: true,
    installationId: 'ins_here',
    error: null,
    links: [{ id: 'acc_office', client_account_id: id, label: 'Office', mode: 'gateway' }],
    observation: {
      revision: 1,
      lease_seconds: 15,
      devices: [],
      accounts: [
        {
          account_id: 'acc_office',
          label: 'Office',
          master: { installation_id: 'ins_other', name: 'Studio computer', kind: 'desktop' },
        },
      ],
    },
  };
  return id;
}
test('native remaining lease expires the main notice without another event', async () => {
  const id = connectedDial();
  render(Dial);
  vi.useFakeTimers();
  try {
    vi.mocked(invoke).mockResolvedValue({ ...app.hosted, validForMs: 400 });
    await app.selectHostedMaster(id, 'this_device');
    expect(screen.getByTitle('Calls ring on Studio computer')).toBeTruthy();
    await vi.advanceTimersByTimeAsync(401);
    await tick();
    expect(screen.getByText('Reconnecting…')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Receive calls here' })).toBeNull();
  } finally {
    app.dispose();
    vi.useRealTimers();
  }
});
test('main notice requests an account-specific switch without optimistic success', async () => {
  const id = connectedDial();
  render(Dial);
  await tick();
  expect(screen.getByTitle('Calls ring on Studio computer')).toBeTruthy();
  vi.mocked(invoke).mockResolvedValue({
    ...app.hosted,
    selection: { localAccountId: id, pending: true, error: null },
  });
  expect((await agent.act({ steps: [{ ref: 'Receive calls here', action: 'press' }] })).ok).toBe(
    true,
  );
  expect(invoke).toHaveBeenCalledWith('hosted_select_master', { localId: id, mode: 'this_device' });
  expect(screen.getByTitle('Calls ring on Studio computer')).toBeTruthy();
  expect(screen.queryByRole('button', { name: 'Receive calls here' })).toBeNull();
  app.hosted = {
    ...app.hosted,
    selection: null,
    observation: {
      ...app.hosted.observation!,
      accounts: [
        {
          account_id: 'acc_office',
          label: 'Office',
          master: { installation_id: 'ins_here', name: 'This phone', kind: 'mobile' },
        },
      ],
    },
  };
  await tick();
  expect(screen.getByText('Calls ring here')).toBeTruthy();
  vi.mocked(invoke).mockResolvedValue(app.hosted);
  expect((await agent.act({ steps: [{ ref: 'Incoming call options', action: 'press' }] })).ok).toBe(
    true,
  );
  expect(
    (
      await agent.act({
        steps: [{ ref: 'Incoming call options', action: 'press', args: ['Automatic selection'] }],
      })
    ).ok,
  ).toBe(true);
  expect(invoke).toHaveBeenCalledWith('hosted_select_master', { localId: id, mode: 'automatic' });
});
test('failed switch and disconnected state never claim this device is master', async () => {
  connectedDial();
  render(Dial);
  vi.mocked(invoke).mockRejectedValue(new Error('unavailable'));
  expect((await agent.act({ steps: [{ ref: 'Receive calls here', action: 'press' }] })).ok).toBe(
    true,
  );
  await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('Unable to switch'));
  expect(screen.getByTitle('Calls ring on Studio computer')).toBeTruthy();
  app.hosted = { ...app.hosted, connected: false, observation: null };
  await tick();
  expect(screen.queryByTitle('Calls ring on Studio computer')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Receive calls here' })).toBeNull();
});
test('a pending account binding stays unknown while another account keeps realtime connected', async () => {
  connectedDial();
  app.hosted.observation = { ...app.hosted.observation!, accounts: [] };
  render(Dial);
  expect(screen.getByText('Reconnecting…')).toBeTruthy();
  expect(screen.queryByText('No device available')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Receive calls here' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Incoming call options' })).toBeNull();
});
test('automatic coordination needs no code and reconnect is agent accessible', async () => {
  render(HostedDevices);
  await tick();
  expect(screen.queryByLabelText('Pairing code')).toBeNull();
  expect(screen.getByText(/Devices using the same SIP account connect automatically/)).toBeTruthy();
  expect(agent.snapshot().map((c) => c.label)).toContain('Reconnect');
  vi.mocked(invoke).mockResolvedValue(undefined);
  const result = await agent.act({ steps: [{ ref: 'Reconnect', action: 'press' }] });
  expect(result.ok).toBe(true);
  await waitFor(() => expect(invoke).toHaveBeenCalledWith('hosted_refresh'));
});
test('master label follows server selection and disappears when realtime disconnects', async () => {
  app.hosted = {
    enrolled: true,
    connected: true,
    installationId: 'ins_pc',
    links: [],
    error: null,
    observation: {
      revision: 2,
      lease_seconds: 15,
      devices: [],
      accounts: [
        {
          account_id: 'acc_test',
          label: 'Office',
          master: { installation_id: 'ins_pc', kind: 'desktop', name: 'Desk PC' },
        },
      ],
    },
  };
  render(HostedDevices);
  expect(screen.getByText('Master device: Desk PC (this device)')).toBeTruthy();
  app.hosted = { ...app.hosted, connected: false, observation: null };
  await tick();
  expect(screen.queryByText(/Desk PC/)).toBeNull();
  expect(screen.getByText('Real time disconnected · master unknown')).toBeTruthy();
  vi.mocked(invoke).mockResolvedValue(undefined);
  const result = await agent.act({ steps: [{ ref: 'Reconnect', action: 'press' }] });
  expect(result.ok).toBe(true);
  await waitFor(() => expect(invoke).toHaveBeenCalledWith('hosted_refresh'));
});
