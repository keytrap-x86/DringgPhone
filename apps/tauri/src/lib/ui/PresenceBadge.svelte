<script lang="ts">
  import { contactPresence, presenceText } from '../presence';
  import { locale } from '../i18n.svelte';
  interface Props {
    presence: string;
  }
  let { presence }: Props = $props();
  const status = $derived(contactPresence(presence));
</script>

<span class="contact-presence" data-presence={status}>
  <span class="presence-dot" aria-hidden="true"></span>
  <span>{presenceText(status, locale())}</span>
</span>

<style>
  .contact-presence {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--muted);
    font-size: 11px;
    line-height: 1.5;
    white-space: nowrap;
  }
  .presence-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    border: 1px solid currentColor;
    background: transparent;
    flex-shrink: 0;
  }
  [data-presence='available'] .presence-dot {
    background: var(--accent);
    border-color: var(--accent);
  }
  [data-presence='busy'] .presence-dot {
    background: var(--danger);
    border-color: var(--danger);
  }
  [data-presence='away'] .presence-dot {
    background: currentColor;
    border-radius: 2px;
  }
  [data-presence='offline'] .presence-dot {
    background: currentColor;
  }
</style>
