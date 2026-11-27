<script lang="ts">
  import {
    Phone,
    PhoneOff,
    Mic,
    MicOff,
    Pause,
    Play,
    ArrowUpRight,
    ShieldCheck,
    X,
    Hash,
    Copy,
    AudioLines,
    Users,
  } from '@lucide/svelte';
  import { Button } from '@ui-sdk/svelte/button';
  import { Toggle } from '@ui-sdk/svelte/toggle';
  import { Radio, RadioGroup, RadioIndicator } from '@ui-sdk/svelte/radio';
  import Modal from '../lib/ui/Modal.svelte';
  import TextField from '../lib/ui/TextField.svelte';
  import SelectField from '../lib/ui/SelectField.svelte';
  import { app } from '../lib/app.svelte';
  import type { Call } from '../lib/types';
  import { duration, remoteName, initials } from '../lib/format';
  import { t } from '../lib/i18n.svelte';

  let transferId = $state<number | null>(null);
  let destination = $state('');
  let contactId = $state('');
  let transferMode = $state<string | null>('blind');
  const transferFormId = $props.id();
  let transferOpen = $state(false);
  let transferring = $state(false);
  let keypadId = $state<number | null>(null);
  let audioOpen = $state(false);
  const keys = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '*', '0', '#'];
  const letters: Record<string, string> = {
    '2': 'ABC',
    '3': 'DEF',
    '4': 'GHI',
    '5': 'JKL',
    '6': 'MNO',
    '7': 'PQRS',
    '8': 'TUV',
    '9': 'WXYZ',
  };
  const transferCall = $derived(app.snapshot.calls.find((call) => call.id === transferId));
  const contactOptions = $derived([
    { value: '', label: t('Type a number') },
    ...app.snapshot.contacts.map((contact) => ({
      value: contact.id,
      label: `${contact.name} · ${contact.address}`,
    })),
  ]);
  function eligible(call: Call, capability: 'canMute' | 'canHold' | 'canTransfer' | 'canDtmf') {
    if (call.ended) return false;
    if (call[capability] !== undefined) return call[capability];
    if (capability === 'canHold') return call.active || call.held;
    return call.active && !call.held && !call.transferPending && !call.consultation;
  }
  $effect(() => {
    if (transferOpen && (!transferCall || transferCall.ended)) transferOpen = false;
    if (
      keypadId !== null &&
      !app.snapshot.calls.some((call) => call.id === keypadId && eligible(call, 'canDtmf'))
    )
      keypadId = null;
  });
  function openTransfer(call: Call) {
    transferId = call.id;
    destination = '';
    contactId = '';
    transferMode = 'blind';
    transferOpen = true;
  }
  async function transfer() {
    if (
      transferring ||
      !transferCall ||
      !eligible(transferCall, 'canTransfer') ||
      !destination.trim()
    )
      return;
    transferring = true;
    try {
      if (
        await app.dispatch({
          type: transferMode === 'supervised' ? 'begin_supervised_transfer' : 'transfer',
          callId: transferCall.id,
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
  async function tone(call: Call, digits: string) {
    if (eligible(call, 'canDtmf')) await app.dispatch({ type: 'dtmf', callId: call.id, digits });
  }
  function keydown(event: KeyboardEvent) {
    if (
      transferOpen ||
      event.defaultPrevented ||
      event.metaKey ||
      event.ctrlKey ||
      event.altKey ||
      !/^[0-9*#]$/.test(event.key) ||
      (event.target instanceof HTMLElement &&
        event.target.closest('input, textarea, select, [contenteditable="true"], [role="dialog"]'))
    )
      return;
    const call = app.snapshot.calls.find((call) => call.id === keypadId);
    if (call && eligible(call, 'canDtmf')) {
      event.preventDefault();
      void tone(call, event.key);
    }
  }
</script>

<svelte:window onkeydown={keydown} />
<div class="page-header">
  <div>
    <div class="eyebrow">{t('Phone')}</div>
    <h1>{t('Calls')}</h1>
    <p class="muted">{t('Stay close to the conversation.')}</p>
  </div>
  <Button class="button secondary" onclick={() => app.showMainWindow('dial')}
    ><Phone size={14} />{t('New call')}</Button
  >
</div>
<div class="page-content">
  {#if !app.snapshot.calls.length}
    <div class="empty-state">
      <div class="empty-icon"><Phone size={25} /></div>
      <h2>{t('No active calls')}</h2>
      <p>{t('Your conversations will appear here.')}</p>
      <Button class="button secondary" onclick={() => app.showMainWindow('dial')}
        >{t('New call')}</Button
      >
    </div>
  {:else}
    <div class="call-grid">
      {#each app.snapshot.calls as call (call.id)}
        <article
          class:focused={call.focused && !call.ended}
          class:incoming={call.incoming && call.state === 'incoming' && !call.ended}
          class="call-card panel"
          aria-label={`${t('Call')} ${remoteName(call.remote)}`}
        >
          <div class="row">
            <span class="badge">{t(call.incoming ? 'Incoming' : 'Outgoing')}</span>
            {#if call.focused && !call.ended}<span class="call-focus-label"
                >{t('Selected call')}</span
              >{/if}<span class="grow"></span>
            {#if call.secure}<span title={t('Secure media')}><ShieldCheck size={15} /></span>{/if}
            {#if call.ended}<Button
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
          <div class="call-state" aria-live="polite">
            <span class="status-dot" class:online={call.active && !call.held && !call.ended}
            ></span><span>{call.status ?? t(call.held && !call.ended ? 'held' : call.state)}</span
            ><span class="grow"></span><time>{duration(call.duration)}</time>
          </div>
          {#if call.reason}<p class="muted break-text">{call.reason}</p>{/if}
          {#if call.transfer}<div class="error-banner" role="status">
              <span class="break-text">{call.transfer}</span><Button
                class="icon-button"
                aria-label={t('Dismiss transfer status')}
                disabled={call.transferPending}
                onclick={() => app.dispatch({ type: 'dismiss_transfer', callId: call.id })}
                ><X size={13} /></Button
              >
            </div>{/if}
          {#if call.consultation && !call.ended}
            <section class="consultation-panel" aria-label={t('Supervised transfer')}>
              <div class="row"><Users size={15} /><strong>{t('Supervised transfer')}</strong></div>
              <p class="muted break-text">{call.consultation.destination}</p>
              <p aria-live="polite">
                {t(
                  call.consultation.phase === 'ready'
                    ? 'Speak privately, then complete the transfer.'
                    : call.consultation.phase === 'transferring'
                      ? 'Completing transfer…'
                      : call.consultation.phase === 'failed'
                        ? 'Transfer could not be completed. Return to your caller.'
                        : 'Calling your contact. Your caller is on hold.',
                )}
              </p>
              <div class="row consultation-actions">
                <Button
                  class="button primary"
                  disabled={call.consultation.phase !== 'ready'}
                  onclick={() =>
                    app.dispatch({ type: 'complete_supervised_transfer', callId: call.id })}
                  >{t('Complete transfer')}</Button
                >
                <Button
                  class="button secondary"
                  disabled={call.consultation.phase === 'transferring'}
                  onclick={() =>
                    app.dispatch({ type: 'cancel_supervised_transfer', callId: call.id })}
                  >{t('Return to caller')}</Button
                >
              </div>
            </section>
          {/if}
          <div class="call-controls">
            {#if call.incoming && call.state === 'incoming' && !call.ended}
              <Button
                class="button primary"
                onclick={() => app.dispatch({ type: 'answer', callId: call.id })}
                ><Phone size={15} />{t('Answer')}</Button
              >
              <Button
                class="button danger"
                onclick={() => app.dispatch({ type: 'hangup', callId: call.id })}
                ><PhoneOff size={15} />{t('Decline')}</Button
              >
            {:else if !call.ended}
              {#if call.active || call.held}
                <Toggle
                  class="button secondary call-toggle"
                  aria-label={t('Mute')}
                  disabled={!eligible(call, 'canMute')}
                  bind:pressed={
                    () => call.muted,
                    () => {
                      void app.dispatch({ type: 'mute', callId: call.id });
                    }
                  }
                >
                  {#if call.muted}<MicOff size={15} />{:else}<Mic size={15} />{/if}{t('Mute')}
                </Toggle>
                <Button
                  class="button secondary"
                  disabled={!eligible(call, 'canHold')}
                  aria-pressed={call.held}
                  onclick={() => app.dispatch({ type: 'hold', callId: call.id })}
                >
                  {#if call.held}<Play size={15} />{t('Resume')}{:else}<Pause size={15} />{t(
                      'Hold',
                    )}{/if}
                </Button>
                {#if !call.focused}<Button
                    class="button secondary"
                    disabled={!!call.consultation}
                    onclick={() => app.dispatch({ type: 'focus', callId: call.id })}
                    >{t('Switch to call')}</Button
                  >{/if}
                <Button
                  class="button secondary"
                  disabled={!eligible(call, 'canTransfer')}
                  onclick={() => openTransfer(call)}
                  ><ArrowUpRight size={15} />{t('Transfer')}</Button
                >
                <Toggle
                  class="button secondary call-toggle"
                  aria-label={t('Dial pad')}
                  disabled={!eligible(call, 'canDtmf')}
                  bind:pressed={
                    () => keypadId === call.id,
                    (pressed) => {
                      keypadId = pressed ? call.id : null;
                    }
                  }><Hash size={15} />{t('Dial pad')}</Toggle
                >
              {/if}
              <Button
                class="button danger"
                onclick={() => app.dispatch({ type: 'hangup', callId: call.id })}
                ><PhoneOff size={15} />{t(
                  call.active || call.held ? 'Hang up' : 'Cancel call',
                )}</Button
              >
            {/if}
          </div>
          {#if keypadId === call.id && eligible(call, 'canDtmf')}
            <section class="in-call-keypad" aria-label={t('Dial pad')}>
              <p class="muted">{t('Keypad sends tones to this call.')}</p>
              <div class="keypad">
                {#each keys as key (key)}<Button
                    class="dial-key"
                    aria-label={key}
                    onclick={() => tone(call, key)}
                    ><span>{key}</span><small>{letters[key] || '\u00a0'}</small></Button
                  >{/each}
              </div>
            </section>
          {/if}
          <div class="call-meta">
            <span title={call.account}>{call.account}</span><span>{call.codec || 'SIP'}</span
            ><Button
              class="icon-button"
              aria-label={t('Copy address')}
              onclick={() => app.copy(call.remote)}><Copy size={12} /></Button
            >
          </div>
        </article>
      {/each}
    </div>
    {#if app.snapshot.calls.some((call) => !call.ended)}
      <div class="call-audio">
        <Toggle class="button secondary" bind:pressed={audioOpen}
          ><AudioLines size={15} />{t('Audio devices')}</Toggle
        >
        {#if audioOpen}<section
            class="panel stack call-audio-panel"
            aria-label={t('Audio devices')}
          >
            <SelectField
              label={t('Microphone')}
              value={app.snapshot.input}
              options={app.snapshot.inputChoices.map((choice) => ({
                value: choice.id,
                label: choice.label,
              }))}
              onValueChange={(input) => {
                if (input !== null)
                  void app.dispatch({ type: 'audio', input, output: app.snapshot.output });
              }}
            />
            <SelectField
              label={t('Speaker')}
              value={app.snapshot.output}
              options={app.snapshot.outputChoices.map((choice) => ({
                value: choice.id,
                label: choice.label,
              }))}
              onValueChange={(output) => {
                if (output !== null)
                  void app.dispatch({ type: 'audio', input: app.snapshot.input, output });
              }}
            />
            {#each app.snapshot.audioNotices as notice (notice)}<p
                class="muted break-text"
                role="status"
              >
                {notice}
              </p>{/each}
          </section>{/if}
      </div>
    {/if}
  {/if}
</div>
<Modal
  bind:open={transferOpen}
  busy={transferring}
  title={t('Transfer call')}
  description={t('Choose a contact or enter a number or SIP address.')}
>
  {#snippet footer()}<div class="row modal-actions">
      <Button
        class="button secondary"
        disabled={transferring}
        onclick={() => (transferOpen = false)}>{t('Cancel')}</Button
      >
      <Button
        class="button primary"
        type="submit"
        form={transferFormId}
        disabled={!destination.trim() ||
          transferring ||
          !transferCall ||
          !eligible(transferCall, 'canTransfer')}
        >{t(transferMode === 'supervised' ? 'Call to consult' : 'Transfer')}</Button
      >
    </div>{/snippet}
  <form
    id={transferFormId}
    onsubmit={(event) => {
      event.preventDefault();
      void transfer();
    }}
    class="stack"
  >
    <RadioGroup
      bind:value={transferMode}
      disabled={transferring}
      aria-label={t('Transfer type')}
      class="transfer-modes"
    >
      <label
        ><Radio value="blind"><RadioIndicator /></Radio><span>{t('Blind transfer')}</span></label
      >
      <label
        ><Radio value="supervised"><RadioIndicator /></Radio><span>{t('Supervised transfer')}</span
        ></label
      >
    </RadioGroup>
    <p class="muted">
      {t(
        transferMode === 'supervised'
          ? 'Speak to the recipient before connecting your caller.'
          : 'Send your caller directly to the destination.',
      )}
    </p>
    {#if app.snapshot.contacts.length}<SelectField
        label={t('Contact')}
        bind:value={contactId}
        options={contactOptions}
        disabled={transferring}
        onValueChange={(id) => {
          destination = app.snapshot.contacts.find((contact) => contact.id === id)?.address ?? '';
        }}
      />{/if}
    <TextField
      label={t('Destination')}
      bind:value={destination}
      disabled={transferring}
      onValueChange={() => {
        contactId = '';
      }}
      placeholder={t('Number or SIP address')}
      maxlength={512}
      autocomplete="off"
      spellcheck={false}
    />
    {#if app.error}<div class="error-banner" role="alert">{app.error}</div>{/if}
  </form>
</Modal>
