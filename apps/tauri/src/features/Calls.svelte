<script lang="ts">
  import {
    Phone,
    PhoneOff,
    MicOff,
    Pause,
    Play,
    ArrowUpRight,
    ShieldCheck,
    X,
    Hash,
    Copy,
  } from '@lucide/svelte';
  import { Button } from '@ui-sdk/svelte/button';
  import Modal from '../lib/ui/Modal.svelte';
  import TextField from '../lib/ui/TextField.svelte';
  import { app } from '../lib/app.svelte';
  import { duration, remoteName, initials } from '../lib/format';
  import { t } from '../lib/i18n.svelte';
  let transferId = $state<number | null>(null);
  let destination = $state('');
  const transferFormId = $props.id();
  let transferOpen = $state(false);
  let transferring = $state(false);
  async function transfer() {
    if (transferring || transferId === null || !destination.trim()) return;
    transferring = true;
    try {
      if (
        await app.dispatch({
          type: 'transfer',
          callId: transferId,
          destination: destination.trim(),
        })
      ) {
        transferOpen = false;
        destination = '';
      }
    } finally {
      transferring = false;
    }
  }
</script>

<div class="page-header">
  <div>
    <div class="eyebrow">{t('Phone')}</div>
    <h1>{t('Calls')}</h1>
    <p class="muted">{t('Your conversations will appear here.')}</p>
  </div>
  <Button class="button secondary" onclick={() => (app.view = 'dial')}
    ><Phone size={14} />{t('New call')}</Button
  >
</div>
<div class="page-content">
  {#if !app.snapshot.calls.length}<div class="empty-state">
      <div class="empty-icon"><Phone size={25} /></div>
      <h2>{t('No active calls')}</h2>
      <p>{t('Your conversations will appear here.')}</p>
      <Button class="button secondary" onclick={() => (app.view = 'dial')}>{t('New call')}</Button>
    </div>{:else}
    <div class="call-grid">
      {#each app.snapshot.calls as call (call.id)}<article
          class:focused={call.focused && !call.ended}
          class:incoming={call.incoming && !call.active && !call.ended}
          class="call-card panel"
        >
          <div class="row">
            <span class="badge">{t(call.incoming ? 'Incoming' : 'Outgoing')}</span><span
              class="grow"
            ></span>{#if call.secure}<span title={t('Secure media')}><ShieldCheck size={15} /></span
              >{/if}{#if call.ended}<Button
                class="icon-button"
                aria-label={t('Dismiss')}
                onclick={() => app.dispatch({ type: 'dismiss_call', callId: call.id })}
                ><X size={15} /></Button
              >{/if}
          </div>
          <div class="call-person">
            <div class="avatar">{initials(remoteName(call.remote))}</div>
            <h2>{remoteName(call.remote)}</h2>
            <p class="muted truncate">{call.remote}</p>
          </div>
          <div class="call-state">
            <span class="status-dot" class:online={call.active && !call.held && !call.ended}
            ></span><span>{t(call.state)}</span><span class="grow"></span><time
              >{duration(call.duration)}</time
            >
          </div>
          {#if call.reason}<p class="muted">{call.reason}</p>{/if}
          {#if call.transfer}<div class="error-banner">
              <span>{call.transfer}</span><Button
                class="icon-button"
                aria-label={t('Dismiss')}
                onclick={() => app.dispatch({ type: 'dismiss_transfer', callId: call.id })}
                ><X size={13} /></Button
              >
            </div>{/if}
          <div class="call-controls">
            {#if call.incoming && !call.active && !call.ended}<Button
                class="button primary"
                onclick={() => app.dispatch({ type: 'answer', callId: call.id })}
                ><Phone size={15} />{t('Answer')}</Button
              ><Button
                class="button danger"
                onclick={() => app.dispatch({ type: 'hangup', callId: call.id })}
                ><PhoneOff size={15} />{t('Decline')}</Button
              >
            {:else if !call.ended}
              {#if call.active || call.held}<Button
                  class="button secondary"
                  aria-pressed={call.muted}
                  onclick={() => app.dispatch({ type: 'mute', callId: call.id })}
                  ><MicOff size={15} />{t('Mute')}</Button
                ><Button
                  class="button secondary"
                  aria-pressed={call.held}
                  onclick={() => app.dispatch({ type: 'hold', callId: call.id })}
                  >{#if call.held}<Play size={15} />{t('Resume')}{:else}<Pause size={15} />{t(
                      'Hold',
                    )}{/if}</Button
                >
                {#if !call.focused}<Button
                    class="button secondary"
                    onclick={() => app.dispatch({ type: 'focus', callId: call.id })}
                    >{t('Switch to call')}</Button
                  >{/if}
                <Button
                  class="button secondary"
                  disabled={call.held}
                  onclick={() => {
                    transferId = call.id;
                    transferOpen = true;
                  }}><ArrowUpRight size={15} />{t('Transfer')}</Button
                ><Button
                  class="icon-button"
                  aria-label={t('Send tones')}
                  onclick={() => (app.view = 'dial')}><Hash size={15} /></Button
                >{/if}
              <Button
                class="button danger"
                onclick={() => app.dispatch({ type: 'hangup', callId: call.id })}
                ><PhoneOff size={15} />{t('Hang up')}</Button
              >
            {/if}
          </div>
          <div class="call-meta">
            <span>{call.account}</span><span>{call.codec || 'SIP'}</span><Button
              class="icon-button"
              aria-label={t('Copy address')}
              onclick={() => app.copy(call.remote)}><Copy size={12} /></Button
            >
          </div>
        </article>{/each}
    </div>{/if}
</div>
<Modal
  bind:open={transferOpen}
  busy={transferring}
  title={t('Transfer call')}
  description={t('Destination')}
>
  {#snippet footer()}
    <div class="row modal-actions">
      <Button
        class="button secondary"
        disabled={transferring}
        onclick={() => (transferOpen = false)}>{t('Cancel')}</Button
      >
      <Button
        class="button primary"
        type="submit"
        form={transferFormId}
        disabled={!destination.trim() || transferring}>{t('Transfer')}</Button
      >
    </div>
  {/snippet}
  <form
    id={transferFormId}
    onsubmit={(e) => {
      e.preventDefault();
      void transfer();
    }}
    class="stack"
  >
    <TextField
      label={t('Destination')}
      bind:value={destination}
      disabled={transferring}
      placeholder="sip:1002@example.com"
    />
    {#if app.error}<div class="error-banner" role="alert">{app.error}</div>{/if}
  </form></Modal
>
