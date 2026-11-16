import { render, screen, waitFor } from '@testing-library/svelte';
import { createAgent } from '@ui-sdk/svelte/agent';
import { expect, test, vi } from 'vitest';
import { tick } from 'svelte';
vi.mock('@tauri-apps/api/core', () => ({ isTauri: () => true, invoke: vi.fn() }));
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn(async () => () => {}) }));
import { app, emptySnapshot } from '../src/lib/app.svelte';
import Availability from '../src/lib/ui/Availability.svelte';
import PresenceBadge from '../src/lib/ui/PresenceBadge.svelte';
import { contactPresence, presenceText } from '../src/lib/presence';
const agent = createAgent();

test('an agent discovers every availability choice and requests the chosen value', async () => {
  app.snapshot = structuredClone(emptySnapshot);
  app.snapshot.preferences.language = 'en';
  const change = vi.fn(async () => true);
  render(Availability, { value: 'available', reachable: false, onValueChange: change });
  await tick();
  const controls = agent.snapshot().filter((entry) => !entry.offPage && entry.component !== 'more');
  for (const entry of controls) expect(entry.label).toBeTruthy();
  const control = controls.find((entry) => entry.label === 'My availability');
  expect(control).toBeDefined();
  const choices = control!.items as { value: string; label: string }[];
  expect(choices.map((item) => item.label)).toEqual([
    'Available',
    'Busy',
    'Away',
    'Do not disturb',
  ]);
  const choice = choices.find((item) => item.label === 'Busy');
  expect(choice).toBeDefined();
  const result = await agent.act({
    steps: [{ ref: 'My availability', action: 'setValue', args: [choice!.label] }],
  });
  expect(result.ok, result.error?.message).toBe(true);
  await waitFor(() => expect(change).toHaveBeenCalledWith('busy'));
});

test('a rejected availability change returns to the server value', async () => {
  app.snapshot = structuredClone(emptySnapshot);
  app.snapshot.preferences.language = 'en';
  const change = vi.fn(async () => false);
  render(Availability, { value: 'available', reachable: true, onValueChange: change });
  await tick();
  const result = await agent.act({
    steps: [{ ref: 'My availability', action: 'setValue', args: ['Away'] }],
  });
  expect(result.ok, result.error?.message).toBe(true);
  await waitFor(() => expect(change).toHaveBeenCalledWith('away'));
  await waitFor(() =>
    expect(screen.getByRole('combobox', { name: 'My availability' }).textContent).toContain(
      'Available',
    ),
  );
});

test('unknown or unsupported received presence stays unknown and French labels are distinct', () => {
  expect(contactPresence('Unknown')).toBe('unknown');
  expect(contactPresence('unexpected')).toBe('unknown');
  expect(contactPresence('Available')).toBe('available');
  expect(presenceText('unknown', 'fr')).toBe('Inconnu');
  expect(presenceText('offline', 'fr')).toBe('Hors ligne');
  app.snapshot = structuredClone(emptySnapshot);
  app.snapshot.preferences.language = 'fr';
  render(PresenceBadge, { presence: 'unknown' });
  expect(screen.getByText('Inconnu')).toBeTruthy();
  expect(screen.queryByText('Hors ligne')).toBeNull();
});
