<script lang="ts">
  import { Phone, Delete, ArrowUpRight, Command, Hash } from '@lucide/svelte';
  import { Input } from '@ui-sdk/svelte/input';
  import { Button } from '@ui-sdk/svelte/button';
  import SelectField from '../lib/ui/SelectField.svelte';
  import { app } from '../lib/app.svelte';
  import { t } from '../lib/i18n.svelte';
  import { sanitizePaste } from '../lib/format';
  let destination = $state('');
  let accountId = $state('');
  let newCall = $state(false);
  let sentTones = $state('');
  let toneCall = $state<number | null>(null);
  let zeroTimer: ReturnType<typeof setTimeout> | undefined;
  let suppressZero = false;
  const keys = [
    ['1', ''],
    ['2', 'ABC'],
    ['3', 'DEF'],
    ['4', 'GHI'],
    ['5', 'JKL'],
    ['6', 'MNO'],
    ['7', 'PQRS'],
    ['8', 'TUV'],
    ['9', 'WXYZ'],
    ['*', ''],
    ['0', '+'],
    ['#', ''],
  ];
  const dialable = $derived(
    app.snapshot.accounts.filter(
      (a) =>
        a.enabled &&
        a.registration.toLowerCase().includes('registered') &&
        !a.registration.toLowerCase().includes('unregistered'),
    ),
  );
  const focus = $derived(
    app.snapshot.calls.find((c) => c.focused && c.active && !c.held && !c.ended),
  );
  const tones = $derived(!!focus && !newCall);
  const options = $derived(dialable.map((a) => ({ value: a.id, label: a.title })));
  $effect(() => {
    if (toneCall !== (focus?.id ?? null)) {
      toneCall = focus?.id ?? null;
      sentTones = '';
    }
  });
  $effect(() => {
    if (!dialable.some((a) => a.id === accountId)) accountId = dialable[0]?.id ?? '';
  });
  async function press(key: string) {
    if (key === '0' && suppressZero) {
      suppressZero = false;
      return;
    }
    if (tones) {
      if (await app.dispatch({ type: 'dtmf', digits: key }))
        sentTones = (sentTones + key).slice(-128);
    } else destination += key;
  }
  function startZero() {
    suppressZero = false;
    if (!tones)
      zeroTimer = setTimeout(() => {
        destination += '+';
        suppressZero = true;
      }, 450);
  }
  function stopZero() {
    clearTimeout(zeroTimer);
  }
  async function call() {
    if (
      destination.trim() &&
      accountId &&
      (await app.dispatch({ type: 'call', destination: destination.trim(), accountId }))
    ) {
      destination = '';
      app.view = 'calls';
    }
  }
  function keydown(e: KeyboardEvent) {
    if (
      tones &&
      /^[0-9*#]$/.test(e.key) &&
      !(e.target instanceof HTMLInputElement) &&
      !e.metaKey &&
      !e.ctrlKey &&
      !e.altKey
    ) {
      e.preventDefault();
      void press(e.key);
    }
  }
</script>

<svelte:window onkeydown={keydown} />
<div class="page-header">
  <div>
    <div class="eyebrow">{t('Phone')}</div>
    <h1>{t('Ready when you are')}</h1>
    <p class="muted">{t('A clear line to your next conversation.')}</p>
  </div>
  <span class="badge"
    ><span class:online={dialable.length > 0} class="status-dot"></span>{dialable.length}
    {t('Accounts').toLowerCase()}</span
  >
</div>
<div class="dial-layout page-content">
  <section class="panel dial-panel">
    <div class="section-heading">
      <h2>{t(tones ? 'Send tones' : 'New call')}</h2>
      <Hash size={15} class="muted" />
    </div>
    {#if options.length > 0}<SelectField
        label={t('Calling from')}
        bind:value={accountId}
        {options}
      />{:else}<div class="dial-no-account">
        <span class="status-dot"></span><span>{t('Connect your first account')}</span><Button
          class="button secondary compact-only"
          onclick={() => {
            app.settingsSection = 'accounts';
            app.addAccountRequest++;
            app.view = 'settings';
          }}>{t('Add account')}</Button
        >
      </div>{/if}
    <div class="dial-entry">
      <Input
        id="dial-destination"
        class="dial-input"
        aria-label={t('Number or SIP address')}
        placeholder={tones ? 'DTMF' : '+33 1 23 45 67 89'}
        value={tones ? sentTones : destination}
        onValueChange={(value) => {
          if (!tones) destination = value;
        }}
        spellcheck={false}
        autocomplete="off"
        onkeydown={(e) => {
          if (tones && /^[0-9*#]$/.test(e.key) && !e.metaKey && !e.ctrlKey) {
            e.preventDefault();
            void press(e.key);
          } else if (e.key === 'Enter' && !tones) void call();
        }}
        onpaste={(e) => {
          const text = e.clipboardData?.getData('text');
          if (text) {
            e.preventDefault();
            if (tones) {
              const digits = text.replace(/[^0-9*#]/g, '').slice(0, 32);
              if (digits) void press(digits);
            } else destination = sanitizePaste(text);
          }
        }}
      /><Button
        class="icon-button"
        aria-label={t('Backspace')}
        onclick={() => {
          if (tones) sentTones = sentTones.slice(0, -1);
          else destination = Array.from(destination).slice(0, -1).join('');
        }}><Delete size={17} /></Button
      >
    </div>
    <div class="keypad">
      {#each keys as [key, letters] (key)}<Button
          class="dial-key"
          aria-label={key === '0' ? '0, hold for +' : key}
          onpointerdown={() => {
            if (key === '0') startZero();
          }}
          onpointerup={stopZero}
          onpointerleave={stopZero}
          onpointercancel={stopZero}
          onclick={() => press(key)}><span>{key}</span><small>{letters || '\u00a0'}</small></Button
        >{/each}
    </div>
    {#if tones}<Button class="button secondary dial-call" onclick={() => (newCall = true)}
        ><ArrowUpRight size={16} />{t('Dial a new call')}</Button
      >{:else}<Button
        class="button primary dial-call"
        aria-label={t('Call')}
        disabled={!destination.trim() || !accountId || app.loading}
        onclick={call}><Phone size={16} />{t('Call')}<kbd>↵</kbd></Button
      >{/if}
    {#if newCall && focus}<Button class="button ghost" onclick={() => (newCall = false)}
        >{t('Send tones')}</Button
      >{/if}
  </section>
  <div class="dial-aside">
    <div class="dial-art" aria-hidden="true">
      <div class="dial-art-ring"><Phone size={28} strokeWidth={1.5} /></div>
      <span class="dial-art-line"></span><span class="dial-art-dot"></span>
    </div>
    <h2>
      {t(
        app.snapshot.accounts.length
          ? 'Your conversations will appear here.'
          : 'Connect your first account',
      )}
    </h2>
    <p class="muted">
      {t(
        app.snapshot.accounts.length
          ? 'A clear line to your next conversation.'
          : 'Use your existing SIP provider to make and receive calls.',
      )}
    </p>
    {#if !app.snapshot.accounts.length}<Button
        class="button secondary"
        onclick={() => {
          app.settingsSection = 'accounts';
          app.addAccountRequest++;
          app.view = 'settings';
        }}>{t('Add an account')}<ArrowUpRight size={14} /></Button
      >{/if}
    <div class="keyboard-hint">
      <Command size={12} /><span>L</span><span class="muted">{t('Number or SIP address')}</span>
    </div>
  </div>
</div>
