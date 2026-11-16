<script lang="ts">
  import {
    History,
    Search,
    PhoneIncoming,
    PhoneOutgoing,
    PhoneMissed,
    Phone,
    Copy,
    Trash2,
    ShieldCheck,
  } from '@lucide/svelte';
  import { Input } from '@ui-sdk/svelte/input';
  import { Button } from '@ui-sdk/svelte/button';
  import Modal from '../lib/ui/Modal.svelte';
  import { app } from '../lib/app.svelte';
  import { remoteName, duration, timestamp } from '../lib/format';
  import { t, locale } from '../lib/i18n.svelte';
  let query = $state('');
  let missedOnly = $state(false);
  let clearOpen = $state(false);
  const entries = $derived(
    app.snapshot.history.filter(
      (e) =>
        (!missedOnly || e.missed) &&
        `${e.remote} ${e.account}`.toLowerCase().includes(query.toLowerCase()),
    ),
  );
</script>

<div class="page-header">
  <div>
    <div class="eyebrow">{t('Phone')}</div>
    <h1>{t('History')}</h1>
    <p class="muted">
      {t('Recent activity')} <span class="badge">{app.snapshot.historyTotal}</span>
    </p>
  </div>
  <Button
    class="button ghost"
    disabled={!app.snapshot.history.length}
    onclick={() => (clearOpen = true)}><Trash2 size={14} />{t('Clear history')}</Button
  >
</div>
<div class="page-content">
  <div class="toolbar">
    <div class="search-field">
      <Search size={14} /><Input
        class="input"
        type="search"
        aria-label={t('Search calls')}
        placeholder={t('Search calls')}
        bind:value={query}
      />
    </div>
    <div class="row">
      <Button
        class={`button ${!missedOnly ? 'selected' : ''}`}
        aria-pressed={!missedOnly}
        onclick={() => (missedOnly = false)}>{t('All calls')}</Button
      ><Button
        class={`button ${missedOnly ? 'selected' : ''}`}
        aria-pressed={missedOnly}
        onclick={() => (missedOnly = true)}>{t('Missed')}</Button
      >
    </div>
  </div>
  {#if !entries.length}<div class="empty-state">
      <div class="empty-icon"><History size={24} /></div>
      <h2>{t(query ? 'No matching results' : 'Your call history is empty')}</h2>
      <p>{t(query ? 'Try another search.' : 'Completed conversations will appear here.')}</p>
    </div>{:else}<div class="panel history-list">
      {#each entries as entry (entry.id)}<div class="list-row history-row">
          <div class="history-direction" class:missed={entry.missed}>
            {#if entry.missed}<PhoneMissed size={17} />{:else if entry.incoming}<PhoneIncoming
                size={17}
              />{:else}<PhoneOutgoing size={17} />{/if}
          </div>
          <div class="grow truncate">
            <strong>{entry.displayName || remoteName(entry.remote)}</strong>
            <div class="muted truncate">
              {entry.account} · {t(
                entry.missed
                  ? 'Missed'
                  : entry.answered
                    ? entry.incoming
                      ? 'Incoming'
                      : 'Outgoing'
                    : 'Not answered',
              )}{#if entry.reason && !entry.answered}
                · {entry.reason}{/if}
            </div>
          </div>
          <div class="history-time">
            <span>{timestamp(entry.timestamp, locale())}</span>
            <div class="muted">
              {entry.answered ? duration(entry.duration) : '—'}{#if entry.secure}<ShieldCheck
                  size={11}
                />{/if}
            </div>
          </div>
          <div class="row">
            <Button
              class="icon-button"
              aria-label={`${t('Call back')} ${entry.displayName || remoteName(entry.remote)}`}
              onclick={() => app.dispatch({ type: 'history_call', id: entry.id })}
              ><Phone size={14} /></Button
            ><Button
              class="icon-button"
              aria-label={`${t('Copy address')} ${entry.remote}`}
              onclick={() => app.copy(entry.remote)}><Copy size={14} /></Button
            ><Button
              class="icon-button"
              aria-label={`${t('Delete')} ${entry.displayName || remoteName(entry.remote)}`}
              onclick={() => app.dispatch({ type: 'history_delete', id: entry.id })}
              ><Trash2 size={14} /></Button
            >
          </div>
        </div>{/each}
    </div>{/if}
  {#if app.snapshot.history.length < app.snapshot.historyTotal}<div class="load-more">
      <Button class="button secondary" onclick={() => app.dispatch({ type: 'history_more' })}
        >{t('Load more')}</Button
      >
    </div>{/if}
</div>
<Modal
  bind:open={clearOpen}
  title={t('Clear history')}
  description={locale() === 'fr'
    ? 'Tous les appels seront supprimés de cet appareil.'
    : 'All call records will be removed from this device.'}
  ><div class="row modal-actions">
    <Button class="button secondary" onclick={() => (clearOpen = false)}>{t('Cancel')}</Button
    ><Button
      class="button danger"
      onclick={async () => {
        if (await app.dispatch({ type: 'history_clear' })) clearOpen = false;
      }}>{t('Clear history')}</Button
    >
  </div></Modal
>
