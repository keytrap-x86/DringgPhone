import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { createAgent } from '@ui-sdk/svelte/agent';
import { beforeEach, expect, test, vi } from 'vitest';
import { tick } from 'svelte';

const native = vi.hoisted(() => ({
  close: vi.fn(async () => {}),
  visible: false,
  focused: false,
  focusHandlers: [] as ((event: { payload: boolean }) => void)[],
}));
vi.mock('@tauri-apps/api/core', () => ({ isTauri: () => true, invoke: vi.fn() }));
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn(async () => () => {}) }));
// Vitest resolves this root entry's virtual CSS as raw Svelte; browser tests verify the styles.
vi.mock('../src/App.svelte?svelte&type=style&lang.css', () => ({}));
vi.mock('@tauri-apps/api/window', () => ({
  getCurrentWindow: () => ({
    onFocusChanged: async (handler: (event: { payload: boolean }) => void) => {
      native.focusHandlers.push(handler);
      return () => {
        native.focusHandlers = native.focusHandlers.filter((entry) => entry !== handler);
      };
    },
    isVisible: async () => native.visible,
    isFocused: async () => native.focused,
    close: native.close,
    minimize: vi.fn(),
    toggleMaximize: vi.fn(),
  }),
}));

import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import { app, emptySnapshot } from '../src/lib/app.svelte';
import App from '../src/App.svelte';
const agent = createAgent();

beforeEach(() => {
  app.dispose();
  window.history.replaceState({}, '', '/');
  app.snapshot = structuredClone(emptySnapshot);
  app.snapshot.preferences.language = 'en';
  app.view = 'dial';
  app.connected = false;
  app.native = true;
  app.error = null;
  app.notice = null;
  vi.mocked(listen).mockClear();
  native.close.mockClear();
  native.visible = false;
  native.focused = false;
  native.focusHandlers = [];
  vi.mocked(invoke)
    .mockReset()
    .mockImplementation(async (command, args) => {
      if (command === 'hosted_state')
        return {
          paired: false,
          pairingPending: false,
          connected: false,
          installationId: null,
          observation: null,
          error: null,
          accountIds: [],
          links: [],
        };
      await Promise.resolve();
      if (
        command === 'dispatch' &&
        (args as { action?: { type: string } })?.action?.type === 'clear_missed'
      )
        app.snapshot.missed = 0;
      return JSON.parse(JSON.stringify(app.snapshot));
    });
});

test('dedicated call route subscribes to calls without navigation or workspace view actions', async () => {
  window.history.replaceState({}, '', '/?window=call');
  render(App);
  await waitFor(() =>
    expect(screen.getByRole('heading', { name: 'No active calls' })).toBeTruthy(),
  );
  expect(screen.getByRole('main', { name: 'Calls' })).toBeTruthy();
  expect(screen.queryByRole('navigation')).toBeNull();
  expect(listen).toHaveBeenCalledWith('dringg://state', expect.any(Function));
  expect(listen).not.toHaveBeenCalledWith('dringg://navigate', expect.any(Function));
  expect(invoke).not.toHaveBeenCalledWith('hosted_state');
  expect(invoke).not.toHaveBeenCalledWith(
    'dispatch',
    expect.objectContaining({ action: expect.objectContaining({ type: 'view' }) }),
  );
  await tick();
  const controls = agent.snapshot().filter((entry) => !entry.offPage && entry.component !== 'more');
  for (const entry of controls) expect(entry.label, `${entry.component} lacks a name`).toBeTruthy();
  expect(controls.map((entry) => entry.label)).toContain('Close window');
  const closed = await agent.act({ steps: [{ ref: 'Close window', action: 'press' }] });
  expect(closed.ok, closed.error?.message).toBe(true);
  expect(native.close).toHaveBeenCalledOnce();
  expect(invoke).not.toHaveBeenCalledWith('dispatch', { action: { type: 'quit' } });
});

test('snapshot updates preserve the main window workspace selection', async () => {
  app.view = 'contacts';
  await app.start();
  const subscription = vi.mocked(listen).mock.calls.find(([name]) => name === 'dringg://state');
  const receive = subscription?.[1] as (event: { payload: typeof app.snapshot }) => void;
  const next = structuredClone(emptySnapshot);
  next.calls = [{ id: 42, active: true } as (typeof next.calls)[number]];
  receive({ payload: next });
  expect(app.snapshot.calls[0].id).toBe(42);
  expect(app.view).toBe('contacts');
});

test('call window and main window reopening use bounded native commands', async () => {
  await app.showCallWindow();
  expect(invoke).toHaveBeenCalledWith('show_call_window');
  window.history.replaceState({}, '', '/?window=call');
  await app.showMainWindow('dial');
  expect(invoke).toHaveBeenCalledWith('show_main_window', { route: 'dial' });
  vi.mocked(invoke).mockRejectedValueOnce(new Error('unavailable'));
  await app.showCallWindow();
  expect(app.error).toBe('The call window could not be opened.');
});

test('only a visible focused call window acknowledges missed calls without changing presence view', async () => {
  window.history.replaceState({}, '', '/?window=call');
  app.snapshot.missed = 2;
  const domFocus = vi.spyOn(document, 'hasFocus').mockReturnValue(true);
  try {
    render(App);
    await waitFor(() => expect(app.connected).toBe(true));
    await tick();
    expect(app.snapshot.missed).toBe(2);
    expect(invoke).not.toHaveBeenCalledWith('dispatch', { action: { type: 'clear_missed' } });

    native.focusHandlers.forEach((handler) => handler({ payload: true }));
    await tick();
    expect(app.snapshot.missed).toBe(2);

    native.visible = true;
    native.focusHandlers.forEach((handler) => handler({ payload: false }));
    await tick();
    expect(app.snapshot.missed).toBe(2);

    native.focusHandlers.forEach((handler) => handler({ payload: true }));
    await waitFor(() => expect(app.snapshot.missed).toBe(0));
    expect(invoke).toHaveBeenCalledWith('dispatch', { action: { type: 'clear_missed' } });
    expect(invoke).not.toHaveBeenCalledWith(
      'dispatch',
      expect.objectContaining({ action: expect.objectContaining({ type: 'view' }) }),
    );
  } finally {
    domFocus.mockRestore();
  }
});

test('a connecting inbound call hides Answer and disabled native capabilities block shortcuts', async () => {
  app.snapshot.calls = [
    {
      id: 17,
      remote: 'sip:603@example.invalid',
      account: 'Office',
      state: 'connecting',
      incoming: true,
      active: false,
      ended: false,
      held: false,
      muted: false,
      secure: false,
      codec: '',
      duration: 0,
      reason: '',
      transfer: null,
      focused: true,
      canMute: false,
      canHold: false,
    },
  ];
  render(App);
  await waitFor(() => expect(app.connected).toBe(true));
  expect(screen.queryByRole('button', { name: 'Answer', exact: true })).toBeNull();
  await userEvent.setup().keyboard('{Control>}{Shift>}amp{/Shift}{/Control}');
  expect(invoke).not.toHaveBeenCalledWith('dispatch', { action: { type: 'answer', callId: 17 } });
  expect(invoke).not.toHaveBeenCalledWith('dispatch', { action: { type: 'mute', callId: 17 } });
  expect(invoke).not.toHaveBeenCalledWith('dispatch', { action: { type: 'hold', callId: 17 } });
});
