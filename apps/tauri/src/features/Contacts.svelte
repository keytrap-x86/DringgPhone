<script lang="ts">
  import {
    Users,
    Search,
    Plus,
    Upload,
    Download,
    Phone,
    Pencil,
    Trash2,
    Copy,
  } from '@lucide/svelte';
  import { Button } from '@ui-sdk/svelte/button';
  import { Input } from '@ui-sdk/svelte/input';
  import { Textarea } from '@ui-sdk/svelte/textarea';
  import { Field, FieldLabel } from '@ui-sdk/svelte/field';
  import { invoke } from '@tauri-apps/api/core';
  import Modal from '../lib/ui/Modal.svelte';
  import TextField from '../lib/ui/TextField.svelte';
  import PresenceBadge from '../lib/ui/PresenceBadge.svelte';
  import { app } from '../lib/app.svelte';
  import type { Contact } from '../lib/types';
  import { initials, sanitizePaste } from '../lib/format';
  import { t, locale } from '../lib/i18n.svelte';
  let query = $state(app.contactQuery);
  $effect(() => {
    app.contactQuery = query;
  });
  let editOpen = $state(false);
  let saving = $state(false);
  let deleteId = $state<string | null>(null);
  let deleteOpen = $state(false);
  let draft = $state({ id: '', name: '', address: '', email: '', notes: '' });
  let importInput: HTMLInputElement;
  const normalizedQuery = $derived(query.trim().toLowerCase());
  const numericQuery = $derived(sanitizePaste(normalizedQuery));
  const contacts = $derived(
    app.snapshot.contacts.filter(
      (c) =>
        `${c.name} ${c.address} ${c.email} ${c.notes}`.toLowerCase().includes(normalizedQuery) ||
        (!!numericQuery &&
          numericQuery !== normalizedQuery &&
          c.address.toLowerCase().includes(numericQuery)),
    ),
  );
  function edit(contact?: Contact) {
    draft = contact
      ? {
          id: contact.id,
          name: contact.name,
          address: contact.address,
          email: contact.email,
          notes: contact.notes,
        }
      : { id: '', name: '', address: '', email: '', notes: '' };
    editOpen = true;
  }
  async function save() {
    if (saving) return;
    saving = true;
    try {
      if (await app.dispatch({ type: 'save_contact', contact: draft })) editOpen = false;
    } finally {
      saving = false;
    }
  }
  async function importCsv(e: Event) {
    const input = e.target as HTMLInputElement;
    try {
      const file = input.files?.[0];
      if (!file) return;
      if (file.size > 5 * 1024 * 1024) {
        app.error = 'CSV import is limited to 5 MiB.';
        return;
      }
      await app.dispatch({ type: 'contacts_import', csv: await file.text() });
    } catch {
      app.error = 'The selected CSV file could not be read.';
    } finally {
      input.value = '';
    }
  }
  async function exportCsv() {
    try {
      await invoke('contacts_export_file');
    } catch (e) {
      app.error = String(e);
    }
  }
</script>

<div class="page-header">
  <div>
    <div class="eyebrow">{t('Workspace')}</div>
    <h1>{t('Contacts')}</h1>
    <p class="muted">{t('Your people, one click away')}</p>
  </div>
  <Button class="button primary" onclick={() => edit()}><Plus size={14} />{t('Add contact')}</Button
  >
</div>
<div class="page-content">
  <div class="toolbar">
    <div class="search-field">
      <Search size={14} /><Input
        class="input"
        type="search"
        aria-label={t('Search contacts')}
        placeholder={t('Search contacts')}
        bind:value={query}
      />
    </div>
    <div class="row">
      <input
        class="sr-only"
        type="file"
        accept=".csv,text/csv"
        bind:this={importInput}
        onchange={importCsv}
        tabindex="-1"
        aria-label={t('Import CSV')}
      /><Button class="button ghost" onclick={() => importInput.click()}
        ><Upload size={14} />{t('Import CSV')}</Button
      ><Button class="button ghost" disabled={!app.snapshot.contacts.length} onclick={exportCsv}
        ><Download size={14} />{t('Export CSV')}</Button
      >
    </div>
  </div>
  {#if !contacts.length}<div class="empty-state">
      <div class="empty-icon"><Users size={25} /></div>
      <h2>{t(query ? 'No matching results' : 'Keep your contacts close')}</h2>
      <p>{t(query ? 'Try another search.' : 'Add a contact or import a CSV address book.')}</p>
      {#if !query}<Button class="button secondary" onclick={() => edit()}
          ><Plus size={14} />{t('Add contact')}</Button
        >{/if}
    </div>{:else}<div class="panel">
      {#each contacts as contact (contact.id)}<div class="list-row contact-row">
          <div class="avatar small">{initials(contact.name)}</div>
          <div class="grow truncate contact-details">
            <strong>{contact.name}</strong>
            <div class="muted truncate">
              {contact.address}{#if contact.email}
                · {contact.email}{/if}
            </div>
            <PresenceBadge presence={contact.presence} />
          </div>
          <div class="row contact-actions">
            <Button
              class="icon-button"
              aria-label={`${t('Call')} ${contact.name}`}
              onclick={() =>
                app.dispatch({ type: 'call', destination: contact.address, accountId: null })}
              ><Phone size={14} /></Button
            ><Button
              class="icon-button"
              aria-label={`${t('Copy address')} ${contact.name}`}
              onclick={() => app.copy(contact.address)}><Copy size={14} /></Button
            ><Button
              class="icon-button"
              aria-label={`${t('Edit contact')} ${contact.name}`}
              onclick={() => edit(contact)}><Pencil size={14} /></Button
            ><Button
              class="icon-button"
              aria-label={`${t('Delete')} ${contact.name}`}
              onclick={() => {
                deleteId = contact.id;
                deleteOpen = true;
              }}><Trash2 size={14} /></Button
            >
          </div>
        </div>{/each}
    </div>{/if}
</div>
<Modal bind:open={editOpen} busy={saving} title={t(draft.id ? 'Edit contact' : 'Add contact')}>
  {#snippet footer()}
    <div class="row modal-actions">
      <Button class="button secondary" disabled={saving} onclick={() => (editOpen = false)}
        >{t('Cancel')}</Button
      >
      <Button
        class="button primary"
        type="submit"
        form="contact-editor-form"
        disabled={saving || !draft.name.trim() || !draft.address.trim()}>{t('Save')}</Button
      >
    </div>
  {/snippet}
  <form
    id="contact-editor-form"
    class="stack"
    onsubmit={(e) => {
      e.preventDefault();
      void save();
    }}
  >
    <TextField label={t('Name')} bind:value={draft.name} required maxlength={256} /><TextField
      label={t('Address')}
      bind:value={draft.address}
      required
      placeholder="+33123456789 / sip:hello@example.com"
    /><TextField label={t('Email')} bind:value={draft.email} type="email" /><Field class="field"
      ><FieldLabel>{t('Notes')}</FieldLabel><Textarea
        class="input"
        bind:value={draft.notes}
        rows={3}
      /></Field
    >{#if app.error}<p class="error-banner" role="alert">{app.error}</p>{/if}
  </form></Modal
>
<Modal
  bind:open={deleteOpen}
  title={t('Delete')}
  description={locale() === 'fr'
    ? 'Ce contact sera supprimé de cet appareil.'
    : 'This contact will be removed from this device.'}
  ><div class="row modal-actions">
    <Button class="button secondary" onclick={() => (deleteOpen = false)}>{t('Cancel')}</Button
    ><Button
      class="button danger"
      onclick={async () => {
        if (deleteId && (await app.dispatch({ type: 'delete_contact', id: deleteId })))
          deleteOpen = false;
      }}>{t('Delete')}</Button
    >
  </div></Modal
>

<style>
  .contact-details {
    min-width: 0;
  }
  .contact-details strong {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .contact-actions {
    flex-shrink: 0;
  }
  @media (max-width: 640px) {
    .contact-actions {
      display: grid;
      grid-template-columns: repeat(2, 28px);
      gap: 4px;
    }
  }
</style>
