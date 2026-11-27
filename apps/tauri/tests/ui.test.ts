import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { createAgent } from '@ui-sdk/svelte/agent';
import { beforeEach, expect, test, vi } from 'vitest';
import { tick } from 'svelte';
vi.mock('@tauri-apps/api/core', () => ({ isTauri: () => true, invoke: vi.fn() }));
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn(async () => () => {}) }));
vi.mock('@tauri-apps/api/window', () => ({
  getCurrentWindow: () => ({
    onFocusChanged: async () => () => {},
    close: vi.fn(),
    minimize: vi.fn(),
    toggleMaximize: vi.fn(),
  }),
}));
import { invoke } from '@tauri-apps/api/core';
import { app, emptySnapshot } from '../src/lib/app.svelte';
import Settings from '../src/features/Settings.svelte';
import Contacts from '../src/features/Contacts.svelte';
import Showcase from '../src/lib/Showcase.svelte';
const agent = createAgent();
beforeEach(() => {
  app.snapshot = structuredClone(emptySnapshot);
  app.settingsSection = 'general';
  app.contactQuery = '';
  app.snapshot.preferences.language = 'en';
  app.native = true;
  app.error = null;
  app.loading = false;
  vi.mocked(invoke)
    .mockReset()
    .mockImplementation(async (_command, args) => {
      const action = (
        args as { action?: { type: string; preferences?: typeof app.snapshot.preferences } }
      )?.action;
      const next = JSON.parse(JSON.stringify(app.snapshot));
      if (action?.type === 'preferences' && action.preferences)
        next.preferences = action.preferences;
      return next;
    });
});
test('agent discovers settings and changes the selected theme through native dispatch', async () => {
  render(Settings);
  await tick();
  const controls = agent.snapshot().filter((entry) => !entry.offPage && entry.component !== 'more');
  for (const entry of controls)
    expect(entry.label, `${entry.component} has no accessible name`).toBeTruthy();
  expect(controls.map((entry) => entry.label)).toEqual(
    expect.arrayContaining([
      'Theme',
      'Language',
      'Incoming calls',
      'Missed calls',
      'Launch at login',
    ]),
  );
  const changed = await agent.act({
    steps: [{ ref: 'Theme', action: 'setValue', args: ['Dark'] }],
  });
  expect(changed.ok, changed.error?.message).toBe(true);
  await waitFor(() => expect(app.snapshot.preferences.theme).toBe('dark'));
  expect(invoke).toHaveBeenCalledWith(
    'dispatch',
    expect.objectContaining({
      action: expect.objectContaining({
        type: 'preferences',
        preferences: expect.objectContaining({ theme: 'dark' }),
      }),
    }),
  );
});
test('every general preference switch works with Space and dispatches the new value', async () => {
  render(Settings);
  const user = userEvent.setup();
  for (const [label, key] of [
    ['Incoming calls', 'incomingNotifications'],
    ['Missed calls', 'missedNotifications'],
    ['Show menu bar icon', 'showTrayIcon'],
    ['Keep running when the window closes', 'keepRunningInTray'],
    ['Launch at login', 'launchAtLogin'],
  ] as const) {
    const control = screen.getByRole('switch', { name: label });
    const before = app.snapshot.preferences[key];
    control.focus();
    await user.keyboard(' ');
    await waitFor(() => expect(app.snapshot.preferences[key]).toBe(!before));
    expect(control.getAttribute('aria-checked')).toBe(String(!before));
  }
});
test('contact creation validates required fields, submits values, and supports cancellation', async () => {
  render(Contacts);
  const user = userEvent.setup();
  await user.click(screen.getAllByRole('button', { name: 'Add contact' })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add contact' });
  expect(dialog).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Save', exact: true }).hasAttribute('disabled')).toBe(
    true,
  );
  await user.type(screen.getByRole('textbox', { name: 'Name', exact: true }), 'Test contact');
  await user.type(
    screen.getByRole('textbox', { name: 'Address', exact: true }),
    'sip:test@example.invalid',
  );
  await user.click(screen.getByRole('button', { name: 'Save', exact: true }));
  await waitFor(() =>
    expect(invoke).toHaveBeenCalledWith(
      'dispatch',
      expect.objectContaining({
        action: expect.objectContaining({
          type: 'save_contact',
          contact: expect.objectContaining({
            name: 'Test contact',
            address: 'sip:test@example.invalid',
          }),
        }),
      }),
    ),
  );
  await user.click(screen.getAllByRole('button', { name: 'Add contact' })[0]);
  await user.click(screen.getByRole('button', { name: 'Cancel', exact: true }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});
test('showcase dialog restores trigger focus and switch/checkbox support keyboard changes', async () => {
  render(Showcase);
  const user = userEvent.setup();
  const toggle = screen.getByRole('switch', { name: 'Preview incoming call notifications' });
  toggle.focus();
  await user.keyboard(' ');
  expect(toggle.getAttribute('aria-checked')).toBe('false');
  const checkbox = screen.getByRole('checkbox', { name: 'Remember this preview choice' });
  checkbox.focus();
  await user.keyboard(' ');
  expect(checkbox.getAttribute('aria-checked')).toBe('true');
  await user.click(screen.getByRole('tab', { name: 'Interaction patterns' }));
  const trigger = screen.getByRole('button', { name: 'Open preview dialog' });
  await user.click(trigger);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(trigger);
});
test('agent can read and change the showcase fields using their visible labels', async () => {
  render(Showcase);
  await tick();
  const entries = agent.snapshot().filter((entry) => !entry.offPage && entry.component !== 'more');
  for (const entry of entries) expect(entry.label, `${entry.component} lacks a name`).toBeTruthy();
  const result = await agent.act({
    steps: [
      { ref: 'Preview display name', action: 'setValue', args: ['Updated preview'] },
      { ref: 'Preview transport', action: 'setValue', args: ['TCP'] },
      { ref: 'Preview incoming call notifications', action: 'setChecked', args: [false] },
    ],
  });
  expect(result.ok, result.error?.message).toBe(true);
  expect(
    (screen.getByRole('textbox', { name: 'Preview display name' }) as HTMLInputElement).value,
  ).toBe('Updated preview');
  expect(screen.getByRole('combobox', { name: 'Preview transport' }).textContent).toContain('TCP');
  expect(
    screen
      .getByRole('switch', { name: 'Preview incoming call notifications' })
      .getAttribute('aria-checked'),
  ).toBe('false');
});

test('confirmed migration stays open while native import is pending and cannot report a false cancel', async () => {
  app.snapshot.platform = 'macos';
  let finish: (value: unknown) => void = () => {};
  vi.mocked(invoke).mockImplementation(async (command) => {
    if (command === 'import_macos')
      return new Promise((resolve) => {
        finish = resolve;
      });
    return JSON.parse(JSON.stringify(app.snapshot));
  });
  render(Settings);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Import from the macOS app' }));
  await user.click(screen.getByRole('button', { name: 'Import and restart' }));
  expect(screen.getByRole('button', { name: 'Cancel', exact: true }).hasAttribute('disabled')).toBe(
    true,
  );
  await user.keyboard('{Escape}');
  expect(screen.getByRole('dialog', { name: 'Import macOS data?' })).toBeTruthy();
  finish({ accounts: 0 });
  await waitFor(() =>
    expect(screen.queryByRole('dialog', { name: 'Import macOS data?' })).toBeNull(),
  );
});

test('contact search matches formatted telephone numbers as the native address book does', async () => {
  app.snapshot.contacts = [
    {
      id: 'test-contact',
      name: 'Mira',
      address: '+3312345',
      email: 'mira@example.invalid',
      notes: '',
      presence: 'unknown',
    },
  ];
  render(Contacts);
  const user = userEvent.setup();
  await user.type(screen.getByRole('searchbox', { name: 'Search contacts' }), ' +33 (1)23-45 ');
  expect(screen.getByText('Mira', { exact: true })).toBeTruthy();
  expect(screen.queryByText('unknown', { exact: true })).toBeNull();
});

test('audio controls retain device selection, refresh and microphone-settings native actions', async () => {
  app.snapshot.inputChoices = [
    { id: 'default', label: 'System default (MacBook Pro Microphone)' },
    { id: 'usb', label: 'USB microphone' },
  ];
  app.snapshot.outputChoices = [{ id: 'default', label: 'System default (MacBook Pro Speakers)' }];
  app.snapshot.input = 'default';
  app.snapshot.output = 'default';
  render(Settings);
  const user = userEvent.setup();
  await user.click(screen.getByRole('tab', { name: 'Audio', exact: true }));
  await user.click(screen.getByRole('combobox', { name: 'Microphone', exact: true }));
  await user.click(screen.getByRole('option', { name: 'USB microphone', exact: true }));
  expect(invoke).toHaveBeenCalledWith('dispatch', {
    action: { type: 'audio', input: 'usb', output: 'default' },
  });
  await user.click(screen.getByRole('button', { name: 'Refresh', exact: true }));
  expect(invoke).toHaveBeenCalledWith('dispatch', { action: { type: 'refresh' } });
  await user.click(screen.getByRole('button', { name: 'Open System Settings', exact: true }));
  expect(invoke).toHaveBeenCalledWith('open_system_settings', { section: 'microphone' });
});

test('settings quit is agent discoverable and invokes the guarded application quit flow', async () => {
  render(Settings);
  await tick();
  const requested = vi.fn();
  window.addEventListener('dringg:quit', requested);
  try {
    expect(agent.snapshot().map((entry) => entry.label)).toContain('Quit Dringg Phone');
    const result = await agent.act({ steps: [{ ref: 'Quit Dringg Phone', action: 'press' }] });
    expect(result.ok, result.error?.message).toBe(true);
    expect(requested).toHaveBeenCalledTimes(1);
    expect(invoke).not.toHaveBeenCalledWith('dispatch', { action: { type: 'quit' } });
  } finally {
    window.removeEventListener('dringg:quit', requested);
  }
});
