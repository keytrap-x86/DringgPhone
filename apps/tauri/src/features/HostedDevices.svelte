<script lang="ts">
  import { Monitor, Smartphone, Radio } from '@lucide/svelte';
  import { Button } from '@ui-sdk/svelte/button';
  import { app } from '../lib/app.svelte';
  import { locale } from '../lib/i18n.svelte';
  const french = $derived(locale() === 'fr');
</script>

<section class="section hosted-devices">
  <div class="section-heading">
    <h2><Radio size={15} />{french ? 'Appareils connectés' : 'Connected devices'}</h2>
  </div>
  <div class="panel stack hosted-panel">
    {#if app.hosted.error}<p class="error-text">{app.hosted.error}</p>{/if}
    {#if app.hosted.enrolled}
      <p class="muted">
        {french
          ? 'Un ordinateur connecté reçoit les nouveaux appels en priorité. Le téléphone prend le relais après sa déconnexion.'
          : 'A connected computer receives new calls first. Your phone takes over when the computer disconnects.'}
      </p>
      <p class="row">
        <span class="status-dot" class:online={app.hosted.connected}></span>{app.hosted.connected
          ? french
            ? 'Temps réel connecté'
            : 'Real time connected'
          : french
            ? 'Temps réel déconnecté · appareil maître inconnu'
            : 'Real time disconnected · master unknown'}
      </p>
      {#if app.hosted.connected && app.hosted.observation}
        {#each app.hosted.observation.accounts as account (account.account_id)}
          <div class="hosted-account">
            <strong>{account.label}</strong>
            <p class="row">
              {#if account.master?.kind === 'desktop'}<Monitor
                  size={14}
                  aria-hidden="true"
                />{:else}<Smartphone size={14} aria-hidden="true" />{/if}
              {french ? 'Appareil maître : ' : 'Master device: '}{account.master?.name ??
                (french ? 'Aucun appareil disponible' : 'No device available')}{account.master
                ?.installation_id === app.hosted.installationId
                ? french
                  ? ' (cet appareil)'
                  : ' (this device)'
                : ''}
            </p>
          </div>
        {/each}
      {/if}
      <Button class="button secondary" onclick={() => app.reconnectHosted()}
        >{french ? 'Reconnecter' : 'Reconnect'}</Button
      >
    {:else}
      <p class="muted">
        {french
          ? 'Les appareils utilisant le même compte SIP se connectent automatiquement. Ajoutez votre compte SIP pour voir l’appareil maître.'
          : 'Devices using the same SIP account connect automatically. Add your SIP account to see the master device.'}
      </p>
      <Button class="button secondary" onclick={() => app.reconnectHosted()}
        >{french ? 'Reconnecter' : 'Reconnect'}</Button
      >
    {/if}
  </div>
</section>

<style>
  .hosted-panel {
    padding: 14px;
  }
  .hosted-account p {
    margin-block: 4px 0;
    overflow-wrap: anywhere;
  }
  .hosted-account {
    min-width: 0;
  }
  .hosted-account strong {
    overflow-wrap: anywhere;
  }
</style>
