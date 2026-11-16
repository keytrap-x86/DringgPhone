import { invoke, isTauri } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import type { Action, Snapshot } from './types';

export const emptySnapshot: Snapshot = {
  engine: 'Starting',
  network: 'Unknown',
  notificationAuthorization: 'unknown',
  tls: false,
  persistence: 'Starting',
  error: null,
  accounts: [],
  calls: [],
  history: [],
  historyTotal: 0,
  contacts: [],
  inputChoices: [],
  outputChoices: [],
  input: '',
  output: '',
  audioNotices: [],
  missed: 0,
  preferences: {
    ownAvailability: 'available',
    theme: 'system',
    language: 'system',
    incomingNotifications: true,
    missedNotifications: true,
    launchAtLogin: false,
    keepRunningInTray: true,
    showTrayIcon: true,
  },
  version: '0.1.0',
  platform: '',
};
function savedSettingsSection(): string {
  try {
    const value = localStorage.getItem('dringg.settingsSection');
    return value && ['general', 'accounts', 'audio'].includes(value) ? value : 'general';
  } catch {
    return 'general';
  }
}

export type View = 'dial' | 'calls' | 'history' | 'contacts' | 'settings' | 'showcase';
class Application {
  snapshot = $state<Snapshot>(emptySnapshot);
  view = $state<View>('dial');
  settingsSection = $state(savedSettingsSection());
  addAccountRequest = $state(0);
  contactQuery = $state('');
  connected = $state(false);
  loading = $state(true);
  error = $state<string | null>(null);
  notice = $state<string | null>(null);
  native = isTauri();
  private disposed = false;
  private cleanups: (() => void)[] = [];
  async start() {
    this.cleanups.splice(0).forEach((stop) => stop());
    this.disposed = false;
    this.loading = true;
    if (!this.native) {
      this.loading = false;
      this.error =
        'The phone engine is available in the desktop application. Open Dringg Phone to connect your SIP accounts.';
      return;
    }
    try {
      this.cleanups.push(await listen<Snapshot>('dringg://state', (e) => this.accept(e.payload)));
      this.cleanups.push(
        await listen<string>('dringg://navigate', (e) => {
          if (['dial', 'calls', 'history', 'contacts', 'settings'].includes(e.payload))
            this.view = e.payload as View;
        }),
      );
      this.accept(await invoke<Snapshot>('snapshot'));
    } catch (e) {
      this.error = String(e);
    } finally {
      this.loading = false;
      if (this.disposed) this.dispose();
    }
  }
  private accept(next: Snapshot) {
    const becameActive = next.calls.some(
      (c) => c.active && !this.snapshot.calls.some((p) => p.id === c.id && p.active),
    );
    this.snapshot = next;
    this.connected = true;
    if (becameActive) this.view = 'calls';
  }
  async dispatch(action: Action): Promise<boolean> {
    this.error = null;
    if (!this.native) {
      this.error = 'Open the desktop application to use this action.';
      return false;
    }
    try {
      const next = await invoke<Snapshot>('dispatch', { action });
      this.accept(next);
      if (next.error) {
        this.error = next.error;
        return false;
      }
      return true;
    } catch (e) {
      this.error = String(e);
      return false;
    }
  }
  async exportContacts(): Promise<string | null> {
    try {
      return await invoke<string>('contacts_export');
    } catch (e) {
      this.error = String(e);
      return null;
    }
  }
  async copy(text: string) {
    try {
      if (this.native) await invoke('copy_address', { text });
      else await navigator.clipboard.writeText(text);
      this.notice = 'Copied to clipboard';
    } catch {
      this.error = 'Clipboard access was denied.';
    }
  }
  dispose() {
    this.disposed = true;
    this.cleanups.splice(0).forEach((fn) => fn());
  }
}
export const app = new Application();
