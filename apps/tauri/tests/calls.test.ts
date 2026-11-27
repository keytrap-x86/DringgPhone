import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { createAgent } from '@ui-sdk/svelte/agent';
import { beforeEach, expect, test, vi } from 'vitest';
import { tick } from 'svelte';
vi.mock('@tauri-apps/api/core', () => ({ isTauri: () => true, invoke: vi.fn() }));
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn(async () => () => {}) }));
import { invoke } from '@tauri-apps/api/core';
import { app, emptySnapshot } from '../src/lib/app.svelte';
import type { Call } from '../src/lib/types';
import Calls from '../src/features/Calls.svelte';
const agent = createAgent();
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
  canMute: true,
  canHold: true,
  canTransfer: true,
  canDtmf: true,
};
beforeEach(() => {
  app.snapshot = structuredClone(emptySnapshot);
  app.snapshot.preferences.language = 'en';
  app.snapshot.calls = [structuredClone(call)];
  app.snapshot.inputChoices = [{ id: 'default', label: 'Default microphone' }];
  app.snapshot.outputChoices = [
    { id: 'default', label: 'Default speaker' },
    { id: 'usb', label: 'USB speaker' },
  ];
  app.snapshot.input = app.snapshot.output = 'default';
  app.snapshot.contacts = [
    {
      id: 'alice',
      name: 'Alice',
      address: 'sip:602@pbx.test',
      email: '',
      notes: '',
      presence: 'available',
    },
  ];
  app.native = true;
  app.loading = false;
  app.error = null;
  vi.mocked(invoke)
    .mockReset()
    .mockImplementation(async (_command, args) => {
      const action = (args as { action?: { type: string; callId: number } })?.action;
      if (action?.type === 'mute') app.snapshot.calls[0].muted = !app.snapshot.calls[0].muted;
      if (action?.type === 'hold') app.snapshot.calls[0].held = !app.snapshot.calls[0].held;
      return JSON.parse(JSON.stringify(app.snapshot));
    });
});
async function openTransfer() {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Transfer', exact: true }));
  return { user, dialog: within(screen.getByRole('dialog', { name: 'Transfer call' })) };
}
test('agent finds and operates mute, hold, dial pad, transfers and audio', async () => {
  render(Calls);
  await tick();
  const controls = agent.snapshot().filter((entry) => !entry.offPage && entry.component !== 'more');
  for (const entry of controls) expect(entry.label).toBeTruthy();
  expect(controls.map((entry) => entry.label)).toEqual(
    expect.arrayContaining(['Mute', 'Hold', 'Transfer', 'Dial pad', 'Hang up', 'Audio devices']),
  );
  expect((await agent.act({ steps: [{ ref: 'Mute', action: 'toggle' }] })).ok).toBe(true);
  await waitFor(() => expect(app.snapshot.calls[0].muted).toBe(true));
  expect((await agent.act({ steps: [{ ref: 'Hold', action: 'press' }] })).ok).toBe(true);
  await waitFor(() => expect(app.snapshot.calls[0].held).toBe(true));
  expect((await agent.act({ steps: [{ ref: 'Resume', action: 'press' }] })).ok).toBe(true);
  expect((await agent.act({ steps: [{ ref: 'Dial pad', action: 'toggle' }] })).ok).toBe(true);
  expect((await agent.act({ steps: [{ ref: '5', action: 'press' }] })).ok).toBe(true);
  expect(invoke).toHaveBeenCalledWith('dispatch', {
    action: { type: 'dtmf', callId: 42, digits: '5' },
  });
  expect((await agent.act({ steps: [{ ref: 'Audio devices', action: 'toggle' }] })).ok).toBe(true);
  expect(screen.getByRole('combobox', { name: 'Microphone' })).toBeTruthy();
  expect(
    (await agent.act({ steps: [{ ref: 'Speaker', action: 'setValue', args: ['USB speaker'] }] }))
      .ok,
  ).toBe(true);
  expect(invoke).toHaveBeenCalledWith('dispatch', {
    action: { type: 'audio', input: 'default', output: 'usb' },
  });
  expect((await agent.act({ steps: [{ ref: 'Transfer', action: 'press' }] })).ok).toBe(true);
  const contact = await agent.query({ within: 'Contact', text: 'Alice' });
  expect(Array.isArray(contact)).toBe(true);
  expect(
    (
      await agent.act({
        steps: [{ ref: 'Contact', action: 'setValue', args: ['Alice · sip:602@pbx.test'] }],
      })
    ).ok,
  ).toBe(true);
  const result = await agent.act({
    steps: [
      { ref: 'Destination', action: 'setValue', args: ['603'] },
      { ref: 'Transfer type', action: 'setValue', args: ['Supervised transfer'] },
    ],
  });
  expect(result.ok, result.error?.message).toBe(true);
  expect(screen.getByRole('textbox', { name: 'Destination' })).toHaveProperty('value', '603');
  expect((await agent.act({ steps: [{ ref: 'Call to consult', action: 'press' }] })).ok).toBe(true);
  expect(invoke).toHaveBeenCalledWith('dispatch', {
    action: { type: 'begin_supervised_transfer', callId: 42, destination: '603' },
  });
  expect((await agent.act({ steps: [{ ref: 'Hang up', action: 'press' }] })).ok).toBe(true);
  expect(invoke).toHaveBeenCalledWith('dispatch', { action: { type: 'hangup', callId: 42 } });
});
test('mute works with Space and hold resumes through the same call ID', async () => {
  render(Calls);
  const user = userEvent.setup();
  const mute = screen.getByRole('button', { name: 'Mute', exact: true });
  mute.focus();
  await user.keyboard(' ');
  await waitFor(() => expect(mute.getAttribute('aria-pressed')).toBe('true'));
  await user.click(screen.getByRole('button', { name: 'Hold', exact: true }));
  await user.click(screen.getByRole('button', { name: 'Resume', exact: true }));
  expect(invoke).toHaveBeenCalledWith('dispatch', { action: { type: 'hold', callId: 42 } });
});
test('blind transfer accepts a saved contact and cancel restores trigger focus', async () => {
  render(Calls);
  const { user, dialog } = await openTransfer();
  expect(
    dialog.getByRole('button', { name: 'Transfer', exact: true }).hasAttribute('disabled'),
  ).toBe(true);
  await user.click(dialog.getByRole('combobox', { name: 'Contact' }));
  await user.click(screen.getByRole('option', { name: 'Alice · sip:602@pbx.test' }));
  expect(dialog.getByRole('textbox', { name: 'Destination' })).toHaveProperty(
    'value',
    'sip:602@pbx.test',
  );
  await user.click(dialog.getByRole('button', { name: 'Transfer', exact: true }));
  expect(invoke).toHaveBeenCalledWith('dispatch', {
    action: { type: 'transfer', callId: 42, destination: 'sip:602@pbx.test' },
  });
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await user.click(screen.getByRole('button', { name: 'Transfer', exact: true }));
  await user.click(screen.getByRole('button', { name: 'Cancel', exact: true }));
  await waitFor(() =>
    expect(document.activeElement).toBe(
      screen.getByRole('button', { name: 'Transfer', exact: true }),
    ),
  );
});
test.each(['typed', 'contact'])(
  'supervised transfer begins with a %s destination',
  async (source) => {
    render(Calls);
    const { user, dialog } = await openTransfer();
    await user.click(dialog.getByRole('radio', { name: 'Supervised transfer' }));
    if (source === 'contact') {
      await user.click(dialog.getByRole('combobox', { name: 'Contact' }));
      await user.click(screen.getByRole('option', { name: 'Alice · sip:602@pbx.test' }));
    } else await user.type(dialog.getByRole('textbox', { name: 'Destination' }), ' 604 ');
    await user.click(dialog.getByRole('button', { name: 'Call to consult' }));
    expect(invoke).toHaveBeenCalledWith('dispatch', {
      action: {
        type: 'begin_supervised_transfer',
        callId: 42,
        destination: source === 'contact' ? 'sip:602@pbx.test' : '604',
      },
    });
  },
);
test.each(['dialing', 'ready', 'transferring', 'failed'] as const)(
  'consultation %s gates completion and returning to caller',
  async (phase) => {
    app.snapshot.calls[0].held = true;
    app.snapshot.calls[0].canTransfer = false;
    app.snapshot.calls[0].consultation = { callId: 43, destination: 'sip:602@pbx.test', phase };
    render(Calls);
    const user = userEvent.setup();
    const complete = screen.getByRole('button', { name: 'Complete transfer' });
    const cancel = screen.getByRole('button', { name: 'Return to caller' });
    expect(complete.hasAttribute('disabled')).toBe(phase !== 'ready');
    expect(cancel.hasAttribute('disabled')).toBe(phase === 'transferring');
    if (phase === 'ready') {
      await user.click(complete);
      expect(invoke).toHaveBeenCalledWith('dispatch', {
        action: { type: 'complete_supervised_transfer', callId: 42 },
      });
    }
    if (phase !== 'transferring') {
      await user.click(cancel);
      expect(invoke).toHaveBeenCalledWith('dispatch', {
        action: { type: 'cancel_supervised_transfer', callId: 42 },
      });
    }
  },
);
test('keypad includes its explicit call ID and ignores transfer typing', async () => {
  app.snapshot.calls = [
    { ...call, focused: false },
    { ...call, id: 43, remote: 'sip:601@pbx.test' },
  ];
  render(Calls);
  const user = userEvent.setup();
  const card = within(screen.getByRole('article', { name: 'Call 600' }));
  await user.click(card.getByRole('button', { name: 'Dial pad' }));
  for (const digit of ['1', '*', '#'])
    await user.click(card.getByRole('button', { name: digit, exact: true }));
  await user.keyboard('9');
  for (const digits of ['1', '*', '#', '9'])
    expect(invoke).toHaveBeenCalledWith('dispatch', {
      action: { type: 'dtmf', callId: 42, digits },
    });
  await user.click(card.getByRole('button', { name: 'Transfer', exact: true }));
  vi.mocked(invoke).mockClear();
  await user.type(screen.getByRole('textbox', { name: 'Destination' }), '123#');
  expect(invoke).not.toHaveBeenCalled();
});
test('native capability changes disable tones and transfer; stale dialog cannot submit', async () => {
  render(Calls);
  const { user, dialog } = await openTransfer();
  await user.type(dialog.getByRole('textbox', { name: 'Destination' }), '602');
  app.snapshot.calls = [{ ...call, canTransfer: false, canDtmf: false, canMute: false }];
  await tick();
  expect(
    dialog.getByRole('button', { name: 'Transfer', exact: true }).hasAttribute('disabled'),
  ).toBe(true);
  await user.click(dialog.getByRole('button', { name: 'Cancel' }));
  expect(screen.getByRole('button', { name: 'Dial pad' }).hasAttribute('disabled')).toBe(true);
  expect(screen.getByRole('button', { name: 'Mute' }).hasAttribute('disabled')).toBe(true);
});
test('incoming and dialing calls expose only appropriate call actions', async () => {
  app.snapshot.calls = [{ ...call, incoming: true, active: false, state: 'incoming' }];
  const view = render(Calls);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Answer', exact: true }));
  await user.click(screen.getByRole('button', { name: 'Decline', exact: true }));
  expect(invoke).toHaveBeenCalledWith('dispatch', { action: { type: 'answer', callId: 42 } });
  expect(screen.queryByRole('button', { name: 'Dial pad' })).toBeNull();
  view.unmount();
  app.snapshot.calls = [{ ...call, active: false, state: 'dialing' }];
  render(Calls);
  await user.click(screen.getByRole('button', { name: 'Cancel call' }));
  expect(invoke).toHaveBeenCalledWith('dispatch', { action: { type: 'hangup', callId: 42 } });
});

test('incoming calls that are connecting cannot be answered twice', async () => {
  app.snapshot.calls = [{ ...call, incoming: true, active: false, state: 'connecting' }];
  render(Calls);
  expect(screen.queryByRole('button', { name: 'Answer', exact: true })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Decline', exact: true })).toBeNull();
  expect(screen.getByRole('button', { name: 'Cancel call' })).toBeTruthy();
});

test.each(['Held by remote', 'No audio'])(
  'native %s status stays visible and tones stay disabled',
  async (status) => {
    app.snapshot.calls = [{ ...call, status, canDtmf: false, canMute: false }];
    render(Calls);
    expect(screen.getByText(status, { exact: true })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Dial pad' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: 'Mute' }).hasAttribute('disabled')).toBe(true);
  },
);
