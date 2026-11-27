<script lang="ts">
  import { onMount } from 'svelte';
  import { getCurrentWindow } from '@tauri-apps/api/window';
  import {
    Phone,
    Grid2X2,
    AudioLines,
    History as HistoryIcon,
    Users,
    Settings as SettingsIcon,
    ChevronRight,
    Wifi,
    WifiOff,
    X,
    ArrowUpRight,
    Component,
    LogOut,
  } from '@lucide/svelte';
  import { Button } from '@ui-sdk/svelte/button';
  import { Toast, ToastTitle, ToastRegion, ToastClose, createToaster } from '@ui-sdk/svelte/toast';
  import { useShortcut } from '@ui-sdk/svelte/shortcuts';
  import WindowChrome from './lib/WindowChrome.svelte';
  import Showcase from './lib/Showcase.svelte';
  import Modal from './lib/ui/Modal.svelte';
  import Availability from './lib/ui/Availability.svelte';
  import { presenceText } from './lib/presence';
  import Dial from './features/Dial.svelte';
  import Calls from './features/Calls.svelte';
  import History from './features/History.svelte';
  import Contacts from './features/Contacts.svelte';
  import Settings from './features/Settings.svelte';
  import { app } from './lib/app.svelte';
  import type { View } from './lib/app.svelte';
  import { t, locale } from './lib/i18n.svelte';
  const feedback = createToaster();
  const isCallWindow = app.isCallWindow;
  $effect(() => {
    if (app.notice) {
      feedback(t(app.notice));
      app.notice = null;
    }
  });
  let quitOpen = $state(false);
  let windowFocused = $state(isCallWindow ? false : document.hasFocus());
  const modifier = /Mac/.test(navigator.platform) ? '⌘' : 'Ctrl+';
  let systemDark = $state(window.matchMedia('(prefers-color-scheme: dark)').matches);
  const navigation = [
    { id: 'dial' as View, label: 'Dial', icon: Grid2X2, key: '1' },
    { id: 'calls' as View, label: 'Calls', icon: AudioLines, key: '2' },
    { id: 'history' as View, label: 'History', icon: HistoryIcon, key: '3' },
    { id: 'contacts' as View, label: 'Contacts', icon: Users, key: '4' },
  ];
  const live = $derived(app.snapshot.calls.filter((c) => !c.ended));
  const incoming = $derived(live.filter((c) => c.incoming && c.state === 'incoming'));
  const registered = $derived(
    app.snapshot.accounts.filter((a) => a.enabled && a.registration.toLowerCase() === 'registered')
      .length,
  );
  const reachable = $derived(
    app.connected &&
      ['running', 'ready'].includes(app.snapshot.engine.toLowerCase()) &&
      app.snapshot.network.toLowerCase() === 'online' &&
      registered > 0,
  );
  function navigate(view: View) {
    app.view = view;
    if (view === 'calls' && app.snapshot.calls.length) void app.showCallWindow();
  }
  if (!isCallWindow)
    for (const item of navigation)
      useShortcut(`mod+${item.key}`, () => navigate(item.id), { description: item.label });
  useShortcut(
    'mod+l',
    () => {
      void app.showMainWindow('dial');
      setTimeout(() => document.getElementById('dial-destination')?.focus(), 0);
    },
    { description: 'Focus dial field' },
  );
  useShortcut('mod+,', () => app.showMainWindow('settings'), { description: 'Settings' });
  useShortcut(
    'mod+shift+a',
    () => {
      const c = incoming[0];
      if (c) void app.dispatch({ type: 'answer', callId: c.id });
    },
    { description: 'Answer call' },
  );
  useShortcut(
    'mod+shift+h',
    () => {
      const c = app.snapshot.calls.find((c) => c.focused && !c.ended) ?? live[0];
      if (c) void app.dispatch({ type: 'hangup', callId: c.id });
    },
    { description: 'Hang up' },
  );
  useShortcut(
    'mod+shift+m',
    () => {
      const c = live.find((c) => c.focused && c.canMute !== false);
      if (c) void app.dispatch({ type: 'mute', callId: c.id });
    },
    { description: 'Mute' },
  );
  useShortcut(
    'mod+shift+p',
    () => {
      const c = live.find((c) => c.focused && c.canHold !== false);
      if (c) void app.dispatch({ type: 'hold', callId: c.id });
    },
    { description: 'Hold' },
  );
  useShortcut(
    'mod+shift+c',
    () => {
      const c = live.find((c) => c.focused);
      if (c) void app.copy(c.remote);
    },
    { description: 'Copy call address' },
  );
  $effect(() => {
    document.documentElement.dataset.theme =
      app.snapshot.preferences.theme === 'system'
        ? systemDark
          ? 'dark'
          : 'light'
        : app.snapshot.preferences.theme;
    document.documentElement.lang = locale();
  });
  $effect(() => {
    if (app.connected && !isCallWindow)
      void app.dispatch({
        type: 'view',
        view: app.view,
        query: app.contactQuery,
        active: windowFocused,
        accountId: null,
      });
  });
  $effect(() => {
    if (
      app.connected &&
      (isCallWindow || app.view === 'calls') &&
      windowFocused &&
      app.snapshot.missed > 0
    )
      void app.dispatch({ type: 'clear_missed' });
  });
  onMount(() => {
    void app.start();
    const media = window.matchMedia('(prefers-color-scheme: dark)');
    const change = (e: MediaQueryListEvent) => (systemDark = e.matches);
    media.addEventListener('change', change);
    const onQuit = () => (quitOpen = true);
    window.addEventListener('dringg:quit', onQuit);
    const onFocus = () => {
      if (isCallWindow && app.native) return;
      windowFocused = true;
    };
    window.addEventListener('focus', onFocus);
    const onBlur = () => (windowFocused = false);
    window.addEventListener('blur', onBlur);
    let disposed = false;
    let stopCallFocus: (() => void) | undefined;
    let focusVersion = 0;
    async function updateCallFocus(focused?: boolean) {
      const version = ++focusVersion;
      if (focused === false) {
        windowFocused = false;
        return;
      }
      try {
        const nativeWindow = getCurrentWindow();
        const visible = await nativeWindow.isVisible();
        const actualFocus = focused ?? (await nativeWindow.isFocused());
        if (!disposed && version === focusVersion) windowFocused = Boolean(visible && actualFocus);
      } catch {
        if (!disposed && version === focusVersion) windowFocused = false;
      }
    }
    if (isCallWindow && app.native)
      getCurrentWindow()
        .onFocusChanged(({ payload }) => void updateCallFocus(payload))
        .then((stop) => {
          if (disposed) stop();
          else {
            stopCallFocus = stop;
            void updateCallFocus();
          }
        })
        .catch(() => (windowFocused = false));
    return () => {
      disposed = true;
      stopCallFocus?.();
      app.dispose();
      feedback.dismiss();
      media.removeEventListener('change', change);
      window.removeEventListener('dringg:quit', onQuit);
      window.removeEventListener('focus', onFocus);
      window.removeEventListener('blur', onBlur);
    };
  });
</script>

{#snippet applicationError()}
  {#if app.error || app.snapshot.error}<div class="error-banner app-error" role="alert">
      <span class="grow">{app.error || app.snapshot.error}</span>{#if !app.connected}<Button
          class="button secondary"
          onclick={() => app.start()}>{t('Retry')}</Button
        >{/if}{#if app.snapshot.engine === 'failed'}<Button
          class="button secondary"
          onclick={() => app.dispatch({ type: 'retry_engine' })}>{t('Retry')}</Button
        >{/if}<Button
        class="icon-button"
        aria-label={t('Dismiss')}
        onclick={() => {
          app.error = null;
          if (app.snapshot.error) void app.dispatch({ type: 'dismiss_error' });
        }}><X size={14} /></Button
      >
    </div>{/if}
{/snippet}

<div class="app-shell" class:call-window-shell={isCallWindow}>
  <WindowChrome title={isCallWindow ? `DringgPhone · ${t('Calls')}` : 'DringgPhone'} />
  {#if isCallWindow}
    <main class="call-window-workspace" aria-label={t('Calls')}>
      {@render applicationError()}
      {#if app.loading}<div class="empty-state" aria-live="polite">
          <span class="loading-spinner"></span>
          <p>{t('connecting')}</p>
        </div>{:else}<Calls />{/if}
    </main>
  {:else}
    <div class="shell-body">
      <aside class="sidebar">
        <div class="brand">
          <div class="brand-mark"><Phone size={17} strokeWidth={2.2} /></div>
          <span>dringg<span class="brand-suffix">phone</span></span>
        </div>
        <div class="sidebar-label">{t('Workspace')}</div>
        <nav aria-label={t('Phone')}>
          {#each navigation as item (item.id)}<Button
              class={`nav-item ${app.view === item.id ? 'active' : ''}`}
              aria-current={app.view === item.id ? 'page' : undefined}
              onclick={() => navigate(item.id)}
              ><item.icon size={16} /><span>{t(item.label)}</span
              >{#if item.id === 'calls' && live.length}<span class="nav-count">{live.length}</span
                >{:else if item.id === 'history' && app.snapshot.missed}<span
                  class="nav-count missed">{app.snapshot.missed}</span
                >{:else}<kbd>{modifier}{item.key}</kbd>{/if}</Button
            >{/each}
        </nav>
        <div class="sidebar-spacer"></div>
        <div class="sidebar-connection">
          <span class="status-dot" class:online={reachable}></span>
          <div>
            <strong
              >{registered
                ? `${registered} ${t('Accounts').toLowerCase()}`
                : t('Connect your first account')}</strong
            >
            <p>{t(app.snapshot.engine)}</p>
          </div>
        </div>
        <div class="sidebar-footer">
          <Button
            class={`nav-item ${app.view === 'settings' ? 'active' : ''}`}
            onclick={() => (app.view = 'settings')}
            ><SettingsIcon size={16} /><span>{t('Settings')}</span><kbd>{modifier},</kbd></Button
          >{#if import.meta.env.DEV}<Button
              class={`nav-item ${app.view === 'showcase' ? 'active' : ''}`}
              onclick={() => (app.view = 'showcase')}
              ><Component size={15} /><span>Design system</span></Button
            >{/if}<Button class="nav-item" onclick={() => (quitOpen = true)}
            ><LogOut size={15} /><span>{t('Quit')}</span></Button
          >
          <div class="sidebar-version">DRINGG PHONE <span>v{app.snapshot.version}</span></div>
        </div>
      </aside>
      <main class="workspace">
        {@render applicationError()}
        {#if incoming.length && app.view !== 'calls'}<div class="incoming-banner">
            <Phone size={16} /><span class="grow">{incoming[0].remote} · {t('Incoming')}</span
            ><Button
              class="button primary"
              onclick={() => app.dispatch({ type: 'answer', callId: incoming[0].id })}
              >{t('Answer')}</Button
            ><Button
              class="button danger"
              onclick={() => app.dispatch({ type: 'hangup', callId: incoming[0].id })}
              >{t('Decline')}</Button
            >
          </div>{/if}
        {#if app.loading}<div class="empty-state" aria-live="polite">
            <span class="loading-spinner"></span>
            <p>{locale() === 'fr' ? 'Démarrage du moteur SIP…' : 'Starting the SIP engine…'}</p>
          </div>{:else if app.view === 'dial'}<Dial />{:else if app.view === 'calls'}<Calls
          />{:else if app.view === 'history'}<History />{:else if app.view === 'contacts'}<Contacts
          />{:else if app.view === 'settings'}<Settings />{:else}<Showcase />{/if}
      </main>
      <nav class="compact-nav" aria-label={t('Phone')}>
        {#each navigation as item (item.id)}
          <Button
            class={`compact-nav-item ${app.view === item.id ? 'active' : ''}`}
            aria-current={app.view === item.id ? 'page' : undefined}
            onclick={() => navigate(item.id)}
          >
            <item.icon size={17} /><span>{t(item.label)}</span>
            {#if item.id === 'calls' && live.length}<span class="nav-count">{live.length}</span
              >{:else if item.id === 'history' && app.snapshot.missed}<span class="nav-count"
                >{app.snapshot.missed}</span
              >{/if}
          </Button>
        {/each}
        <Button
          class={`compact-nav-item ${app.view === 'settings' ? 'active' : ''}`}
          aria-current={app.view === 'settings' ? 'page' : undefined}
          onclick={() => (app.view = 'settings')}
          ><SettingsIcon size={17} /><span>{t('Settings')}</span></Button
        >
      </nav>
    </div>
    <footer class="footer-status availability-footer">
      <Availability
        value={app.snapshot.preferences.ownAvailability}
        {reachable}
        disabled={!app.connected}
        onValueChange={(availability) => app.dispatch({ type: 'availability', availability })}
      />
      <span class="footer-divider"></span>
      <span
        class="connection-state"
        title={`${t(app.snapshot.engine)} · ${t(app.snapshot.network)}`}
      >
        {#if reachable}<Wifi size={11} aria-hidden="true" />{:else}<WifiOff
            size={11}
            aria-hidden="true"
          />{/if}
        {presenceText(reachable ? 'connected' : 'disconnected', locale())}
      </span>
      <span class="grow"></span><span class="connection-detail"
        >SIP / {app.snapshot.tls ? 'TLS' : 'UDP · TCP'}</span
      >
    </footer>
  {/if}
</div>
<ToastRegion
  toaster={feedback}
  aria-label={t('Notifications')}
  class="feedback-region"
  data-agent-hidden
  ><Toast class="toast app-toast"
    ><ToastTitle /><ToastClose class="icon-button" aria-label={t('Dismiss')}
      ><X size={13} /></ToastClose
    ></Toast
  ></ToastRegion
>
<Modal
  bind:open={quitOpen}
  title={t('Quit Dringg Phone?')}
  description={live.length ? t('Active calls will end.') : ''}
  ><div class="row modal-actions">
    <Button class="button secondary" onclick={() => (quitOpen = false)}>{t('Cancel')}</Button
    ><Button class="button danger" onclick={() => app.dispatch({ type: 'quit' })}
      >{t('Quit')}</Button
    >
  </div></Modal
>

<style>
  .call-window-shell {
    min-width: 320px;
    min-height: 0;
  }
  .call-window-workspace {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
    min-height: 0;
    overflow: auto;
    background: var(--bg);
  }
  .availability-footer {
    height: 30px;
    min-height: 30px;
    padding: 2px 10px;
    gap: 7px;
    overflow: visible;
  }
  .connection-state {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
  }
  @media (max-width: 640px) {
    .connection-detail {
      display: none;
    }
    .availability-footer {
      height: 28px;
      min-height: 28px;
      padding: 1px 7px;
      gap: 5px;
    }
  }
</style>
