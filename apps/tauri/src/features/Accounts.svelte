<script lang="ts">
  import { Plus, Pencil, Trash2, ShieldCheck, Server, RefreshCw } from '@lucide/svelte';
  import { Button } from '@ui-sdk/svelte/button';
  import Modal from '../lib/ui/Modal.svelte';
  import HostedDevices from './HostedDevices.svelte';
  import TextField from '../lib/ui/TextField.svelte';
  import SelectField from '../lib/ui/SelectField.svelte';
  import SwitchField from '../lib/ui/SwitchField.svelte';
  import { app } from '../lib/app.svelte';
  import type { Account, AccountInput } from '../lib/types';
  import { t, locale } from '../lib/i18n.svelte';
  interface Props {
    addRequested?: number;
  }
  let { addRequested = 0 }: Props = $props();
  const accountFormId = $props.id();
  let open = $state(false);
  let deleteOpen = $state(false);
  let deleteId = $state('');
  function fresh(): AccountInput {
    return {
      id: null,
      username: '',
      domain: '',
      displayName: '',
      authUsername: '',
      outboundProxy: '',
      transport: 'udp',
      srtp: 'off',
      expiry: '',
      allowInsecureSrtp: false,
      enabled: true,
      password: '',
    };
  }
  let draft = $state<AccountInput>(fresh());
  function edit(account?: Account) {
    draft = account ? { ...fresh(), ...account, password: '' } : fresh();
    open = true;
  }
  $effect(() => {
    if (addRequested > 0) edit();
  });
  const insecure = $derived(draft.srtp !== 'off' && draft.transport !== 'tls');
  const valid = $derived(
    !!draft.username.trim() && !!draft.domain.trim() && (!insecure || draft.allowInsecureSrtp),
  );
  async function save() {
    if (await app.dispatch({ type: 'save_account', account: draft })) {
      draft.password = '';
      open = false;
    }
  }
  $effect(() => {
    if (!open) draft.password = '';
  });
</script>

<HostedDevices />
<div class="section-heading">
  <div>
    <h2>{t('SIP accounts')}</h2>
    <p class="muted">{t('Manage your connection to the world.')}</p>
  </div>
  <Button class="button primary" onclick={() => edit()}><Plus size={14} />{t('Add account')}</Button
  >
</div>
{#if !app.snapshot.accounts.length}<div class="empty-state compact">
    <div class="empty-icon"><Server size={24} /></div>
    <h2>{t('Connect your first account')}</h2>
    <p>{t('Use your existing SIP provider to make and receive calls.')}</p>
    <Button class="button secondary" onclick={() => edit()}>{t('Add account')}</Button>
  </div>{:else}<div class="panel">
    {#each app.snapshot.accounts as account (account.id)}<div class="list-row">
        <div class="account-icon"><Server size={16} /></div>
        <div class="grow truncate">
          <strong>{account.title}</strong>
          <div class="muted truncate">
            {account.username}@{account.domain} · {account.transport.toUpperCase()}
          </div>

          {#if account.error}<p class="error-text">{account.error}</p>{/if}
        </div>
        <span class="badge"
          ><span class="status-dot" class:online={account.registration === 'Registered'}></span>{t(
            account.registration,
          )}</span
        ><SwitchField
          label={`${t('Register this account')} ${account.title}`}
          checked={account.enabled}
          onCheckedChange={(enabled) =>
            app.dispatch({ type: 'enable_account', id: account.id, enabled })}
        /><Button
          class="icon-button"
          aria-label={`${t('Edit account')} ${account.title}`}
          onclick={() => edit(account)}><Pencil size={14} /></Button
        ><Button
          class="icon-button"
          aria-label={`${t('Delete')} ${account.title}`}
          onclick={() => {
            deleteId = account.id;
            deleteOpen = true;
          }}><Trash2 size={14} /></Button
        >
      </div>{/each}
  </div>{/if}
<p class="muted security-note">
  <ShieldCheck size={14} />{locale() === 'fr'
    ? 'Les mots de passe sont conservés dans le trousseau du système.'
    : 'Passwords are kept in your operating system’s credential store.'}
</p>
<Modal bind:open title={t(draft.id ? 'Edit account' : 'Add account')}>
  {#snippet footer()}
    <div class="row modal-actions">
      <Button class="button secondary" onclick={() => (open = false)}>{t('Cancel')}</Button>
      <Button class="button primary" type="submit" form={accountFormId} disabled={!valid}
        >{t('Save')}</Button
      >
    </div>
  {/snippet}
  <form
    id={accountFormId}
    class="stack account-form"
    onsubmit={(e) => {
      e.preventDefault();
      void save();
    }}
  >
    <TextField label={t('Display name')} bind:value={draft.displayName} placeholder="Work" />
    <div class="form-grid">
      <TextField
        label={t('Username')}
        bind:value={draft.username}
        required
        autocomplete="username"
      /><TextField
        label={t('Server')}
        bind:value={draft.domain}
        required
        placeholder="sip.example.com:5060"
      />
    </div>
    <TextField
      label={t('Password')}
      bind:value={draft.password}
      type="password"
      autocomplete="new-password"
      placeholder={draft.id
        ? locale() === 'fr'
          ? 'Vide pour conserver le mot de passe'
          : 'Leave blank to keep saved password'
        : ''}
    />
    <div class="form-grid">
      <SelectField
        label={t('Transport')}
        bind:value={draft.transport}
        options={[
          { value: 'udp', label: 'UDP' },
          { value: 'tcp', label: 'TCP' },
          ...(app.snapshot.tls ? [{ value: 'tls', label: 'TLS' }] : []),
        ]}
      /><SelectField
        label={t('Media encryption')}
        bind:value={draft.srtp}
        options={[
          { value: 'off', label: t('Off') },
          { value: 'optional', label: t('Optional') },
          { value: 'mandatory', label: t('Required') },
        ]}
      />
    </div>
    {#if !app.snapshot.tls}<p class="muted">
        {locale() === 'fr'
          ? 'TLS indisponible : le moteur ne l’a pas activé.'
          : 'TLS is unavailable: the engine has not enabled it.'}
      </p>{/if}
    {#if insecure}<div class="security-warning">
        <p>
          {locale() === 'fr'
            ? 'Les clés SRTP seront transmises sans chiffrement de la signalisation.'
            : 'SRTP keys will travel over unencrypted signalling.'}
        </p>
        <SwitchField
          label={locale() === 'fr' ? 'J’accepte ce risque' : 'I accept this risk'}
          bind:checked={draft.allowInsecureSrtp}
        />
      </div>{/if}
    <details>
      <summary>{t('Advanced settings')}</summary>
      <div class="stack">
        <TextField label={t('Authentication username')} bind:value={draft.authUsername} /><TextField
          label={t('Outbound proxy')}
          bind:value={draft.outboundProxy}
          placeholder="sip:proxy.example.com"
        /><TextField
          label={t('Registration expiry (seconds)')}
          bind:value={draft.expiry}
          inputmode="numeric"
          placeholder="0"
        />
      </div>
    </details>
    <SwitchField label={t('Register this account')} bind:checked={draft.enabled} />
    {#if app.error}<div class="error-banner" role="alert">{app.error}</div>{/if}
  </form></Modal
>
<Modal
  bind:open={deleteOpen}
  title={t('Delete')}
  description={locale() === 'fr'
    ? 'Le compte et son mot de passe seront supprimés.'
    : 'The account and its saved password will be removed.'}
  ><div class="row modal-actions">
    <Button class="button secondary" onclick={() => (deleteOpen = false)}>{t('Cancel')}</Button
    ><Button
      class="button danger"
      onclick={async () => {
        if (await app.dispatch({ type: 'delete_account', id: deleteId })) deleteOpen = false;
      }}>{t('Delete')}</Button
    >
  </div></Modal
>
