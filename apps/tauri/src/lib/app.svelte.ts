import { invoke, isTauri } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import type { Action, Snapshot, HostedView } from './types';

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
  hosted = $state<HostedView>({
    enrolled: false,
    connected: false,
    installationId: null,
    observation: null,
    error: null,
    links: [],
  });
  private hostedExpiry: ReturnType<typeof setTimeout> | undefined;
  hostedActionError = $state<string | null>(null);
  settingsSection = $state(savedSettingsSection());
  addAccountRequest = $state(0);
  contactQuery = $state('');
  connected = $state(false);
  loading = $state(true);
  error = $state<string | null>(null);
  notice = $state<string | null>(null);
  native = isTauri();
  get isCallWindow() {
    return new URLSearchParams(window.location.search).get('window') === 'call';
  }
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
      if (!this.isCallWindow) {
        this.cleanups.push(
          await listen<string>('dringg://navigate', (e) => {
            if (['dial', 'calls', 'history', 'contacts', 'settings'].includes(e.payload))
              this.view = e.payload as View;
          }),
        );
        this.cleanups.push(
          await listen<HostedView>('dringg://hosted', (e) => this.acceptHosted(e.payload)),
        );
        this.acceptHosted(await invoke<HostedView>('hosted_state'));
      }
      this.accept(await invoke<Snapshot>('snapshot'));
    } catch (e) {
      this.error = String(e);
    } finally {
      this.loading = false;
      if (this.disposed) this.dispose();
    }
  }
  private acceptHosted(next: HostedView) {
    if (!next || typeof next.enrolled !== 'boolean') return;
    clearTimeout(this.hostedExpiry);
    this.hosted = next;
    if (next.connected)
      this.hostedExpiry = setTimeout(
        () => {
          this.hosted = { ...this.hosted, connected: false, observation: null };
        },
        Math.max(0, Math.min(next.validForMs ?? 3000, 3000)),
      );
  }
  async reconnectHosted() {
    try {
      await invoke('hosted_refresh');
      this.acceptHosted(await invoke<HostedView>('hosted_state'));
    } catch {
      this.error = 'Unable to reconnect to the hosted gateway.';
    }
  }
  async selectHostedMaster(localId: string, mode: 'this_device' | 'automatic') {
    this.hostedActionError = null;
    try {
      this.acceptHosted(await invoke<HostedView>('hosted_select_master', { localId, mode }));
    } catch {
      this.hostedActionError = localId;
    }
  }
  private accept(next: Snapshot) {
    this.snapshot = next;
    this.connected = true;
  }
  async showCallWindow() {
    if (!this.native) {
      this.view = 'calls';
      return;
    }
    try {
      await invoke('show_call_window');
    } catch {
      this.error = 'The call window could not be opened.';
    }
  }
  async showMainWindow(view: View = 'dial') {
    if (!this.isCallWindow || !this.native) {
      this.view = view;
      return;
    }
    try {
      await invoke('show_main_window', { route: view });
    } catch {
      this.error = 'The phone window could not be opened.';
    }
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
    clearTimeout(this.hostedExpiry);
    this.cleanups.splice(0).forEach((fn) => fn());
  }
}
export const app = new Application();
