<script lang="ts">
  import {
    Palette,
    ShieldCheck,
    Headphones,
    Info,
    FolderOpen,
    ExternalLink,
    RefreshCw,
  } from '@lucide/svelte';
  import { Button } from '@ui-sdk/svelte/button';
  import { Tabs, TabsList, TabsTab, TabsPanel } from '@ui-sdk/svelte/tabs';
  import { invoke } from '@tauri-apps/api/core';
  import SelectField from '../lib/ui/SelectField.svelte';
  import SwitchField from '../lib/ui/SwitchField.svelte';
  import Accounts from './Accounts.svelte';
  import Modal from '../lib/ui/Modal.svelte';
  import { app } from '../lib/app.svelte';
  import type { Preferences } from '../lib/types';
  import { t, locale } from '../lib/i18n.svelte';
  let tab = $state(app.settingsSection);
  let importOpen = $state(false);
  let importing = $state(false);
  $effect(() => {
    app.settingsSection = tab;
    try {
      localStorage.setItem('dringg.settingsSection', tab);
    } catch {
      /* Webview storage can be disabled. */
    }
  });
  async function preference(key: keyof Preferences, value: Preferences[keyof Preferences]) {
    await app.dispatch({
      type: 'preferences',
      preferences: { ...app.snapshot.preferences, [key]: value },
    });
  }
  async function system(command: string, section?: 'microphone' | 'notifications') {
    try {
      await invoke(command, section ? { section } : undefined);
    } catch (e) {
      app.error = String(e);
    }
  }
</script>

<div class="page-header">
  <div>
    <div class="eyebrow">{t('Workspace')}</div>
    <h1>{t('Settings')}</h1>
    <p class="muted">{t('Make yourself at home.')}</p>
  </div>
  <span class="badge">v{app.snapshot.version}</span>
</div>
<Tabs bind:value={tab} class="settings-tabs"
  ><TabsList class="tabs" aria-label={t('Settings')}
    ><TabsTab value="general">{t('General')}</TabsTab><TabsTab value="accounts"
      >{t('Accounts')}<span class="nav-count">{app.snapshot.accounts.length}</span></TabsTab
    ><TabsTab value="audio">{t('Audio')}</TabsTab></TabsList
  >
  <TabsPanel value="general" class="page-content settings-content"
    ><section class="section">
      <div class="section-heading"><h2><Palette size={15} />{t('Appearance')}</h2></div>
      <div class="panel settings-panel">
        <div class="settings-row">
          <div>
            <strong>{t('Theme')}</strong>
            <p class="muted">
              {locale() === 'fr'
                ? 'Suivez le système ou choisissez votre ambiance.'
                : 'Follow your system or choose your own.'}
            </p>
          </div>
          <SelectField
            label={t('Theme')}
            value={app.snapshot.preferences.theme}
            options={['system', 'light', 'dark'].map((value) => ({
              value,
              label: t(value[0].toUpperCase() + value.slice(1)),
            }))}
            onValueChange={(value) => {
              if (value === 'system' || value === 'light' || value === 'dark')
                void preference('theme', value);
            }}
          />
        </div>
        <div class="settings-row">
          <strong>{t('Language')}</strong><SelectField
            label={t('Language')}
            value={app.snapshot.preferences.language}
            options={[
              { value: 'system', label: t('System') },
              { value: 'en', label: 'English' },
              { value: 'fr', label: 'Français' },
            ]}
            onValueChange={(value) => {
              if (value === 'system' || value === 'en' || value === 'fr')
                void preference('language', value);
            }}
          />
        </div>
      </div>
    </section>
    <section class="section">
      <div class="section-heading"><h2><ShieldCheck size={15} />{t('Notifications')}</h2></div>
      <div class="panel settings-panel">
        <div class="settings-row">
          <strong>{t('Incoming calls')}</strong><SwitchField
            label={t('Incoming calls')}
            checked={app.snapshot.preferences.incomingNotifications}
            onCheckedChange={(v) => preference('incomingNotifications', v)}
          />
        </div>
        <div class="settings-row">
          <strong>{t('Missed calls')}</strong><SwitchField
            label={t('Missed calls')}
            checked={app.snapshot.preferences.missedNotifications}
            onCheckedChange={(v) => preference('missedNotifications', v)}
          />
        </div>
        <div class="settings-row">
          <span class="muted">{t('Permission')}: {t(app.snapshot.notificationAuthorization)}</span
          ><Button
            class="button ghost"
            onclick={() => system('open_system_settings', 'notifications')}
            ><ExternalLink size={13} />{t('Settings')}</Button
          >
        </div>
      </div>
    </section>
    <section class="section">
      <div class="section-heading"><h2>{t('General')}</h2></div>
      <div class="panel settings-panel">
        <div class="settings-row">
          <strong>{t('Show menu bar icon')}</strong><SwitchField
            label={t('Show menu bar icon')}
            checked={app.snapshot.preferences.showTrayIcon}
            onCheckedChange={(v) => preference('showTrayIcon', v)}
          />
        </div>
        <div class="settings-row">
          <strong>{t('Keep running when the window closes')}</strong><SwitchField
            label={t('Keep running when the window closes')}
            checked={app.snapshot.preferences.keepRunningInTray}
            onCheckedChange={(v) => preference('keepRunningInTray', v)}
          />
        </div>
        <div class="settings-row">
          <strong>{t('Launch at login')}</strong><SwitchField
            label={t('Launch at login')}
            checked={app.snapshot.preferences.launchAtLogin}
            onCheckedChange={(v) => preference('launchAtLogin', v)}
          />
        </div>
      </div>
    </section>
    <section class="section">
      <div class="section-heading"><h2><Info size={15} />{t('Storage & security')}</h2></div>
      <div class="panel storage-panel">
        <div class="row">
          <span class="status-dot" class:online={app.snapshot.tls}></span><span
            >TLS · {app.snapshot.tls ? t('System trust verified') : t('Unavailable')}</span
          >
        </div>
        <p class="muted break-text">{t(app.snapshot.persistence)}</p>
        <p class="muted">
          {locale() === 'fr'
            ? 'Les données de cette application sont séparées de celles de l’application macOS existante.'
            : 'This application stores its data separately from the existing macOS application.'}
        </p>
        <Button class="button secondary" onclick={() => system('reveal_database')}
          ><FolderOpen size={14} />{locale() === 'fr'
            ? 'Afficher le dossier'
            : 'Show data folder'}</Button
        >{#if app.snapshot.platform === 'macos'}<Button
            class="button secondary"
            disabled={app.snapshot.accounts.length > 0 ||
              app.snapshot.historyTotal > 0 ||
              app.snapshot.contacts.length > 0}
            onclick={() => (importOpen = true)}
            >{locale() === 'fr'
              ? 'Importer depuis l’application macOS'
              : 'Import from the macOS app'}</Button
          >
          <p class="muted">
            {locale() === 'fr'
              ? 'Disponible uniquement dans une application vide. L’original est conservé.'
              : 'Available only while this application is empty. The original data is preserved.'}
          </p>{/if}
      </div>
    </section>
    <Button
      class="button secondary"
      onclick={() => window.dispatchEvent(new CustomEvent('dringg:quit'))}
      >{t('Quit Dringg Phone')}</Button
    >
  </TabsPanel>
  <TabsPanel value="accounts" class="page-content settings-content"
    ><Accounts addRequested={app.addAccountRequest} /></TabsPanel
  >
  <TabsPanel value="audio" class="page-content settings-content">
    <section class="section audio-settings">
      <div class="section-heading">
        <h2><Headphones size={14} />{t('Audio devices')}</h2>
        <Button class="button ghost" onclick={() => app.dispatch({ type: 'refresh' })}
          ><RefreshCw size={13} />{t('Refresh')}</Button
        >
      </div>
      <div class="panel audio-device-panel">
        <div class="audio-device-field">
          <SelectField
            label={t('Microphone')}
            value={app.snapshot.input}
            options={app.snapshot.inputChoices.map((c) => ({ value: c.id, label: c.label }))}
            onValueChange={(input) => {
              if (input !== null)
                void app.dispatch({ type: 'audio', input, output: app.snapshot.output });
            }}
          />
        </div>
        <div class="audio-device-field">
          <SelectField
            label={t('Speaker')}
            value={app.snapshot.output}
            options={app.snapshot.outputChoices.map((c) => ({ value: c.id, label: c.label }))}
            onValueChange={(output) => {
              if (output !== null)
                void app.dispatch({ type: 'audio', output, input: app.snapshot.input });
            }}
          />
        </div>
      </div>
      <div class="audio-settings-footer">
        <Button
          class="button secondary"
          onclick={() => system('open_system_settings', 'microphone')}
          ><ExternalLink size={13} />{t('Open System Settings')}</Button
        >
      </div>
      {#each app.snapshot.audioNotices as notice (notice)}<div class="error-banner">
          {notice}
        </div>{/each}
    </section>
  </TabsPanel>
</Tabs>

<Modal
  bind:open={importOpen}
  busy={importing}
  title={locale() === 'fr' ? 'Importer les données macOS ?' : 'Import macOS data?'}
  description={locale() === 'fr'
    ? 'Les comptes, l’historique, les contacts et les réglages seront copiés depuis DringgPhone. Les mots de passe seront copiés via le trousseau système. Cette application redémarrera ; l’original sera conservé.'
    : 'Accounts, history, contacts and settings will be copied from DringgPhone. Passwords will be copied through the system credential store. This application will restart; the original will be preserved.'}
>
  {#snippet footer()}
    <div class="row modal-actions">
      <Button class="button secondary" disabled={importing} onclick={() => (importOpen = false)}
        >{t('Cancel')}</Button
      ><Button
        class="button primary"
        onclick={async () => {
          importing = true;
          try {
            await invoke('import_macos');
            importOpen = false;
          } catch (e) {
            app.error = String(e);
          } finally {
            importing = false;
          }
        }}
        >{importing
          ? locale() === 'fr'
            ? 'Importation en cours…'
            : 'Importing…'
          : locale() === 'fr'
            ? 'Importer et redémarrer'
            : 'Import and restart'}</Button
      >
    </div>
  {/snippet}
  {#if app.error}<p class="error-banner" role="alert">{app.error}</p>{/if}
</Modal>
