<script lang="ts">
  import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
  } from '@ui-sdk/svelte/select';
  import { ChevronDown, Check } from '@lucide/svelte';
  import type { OwnAvailability } from '../types';
  import { availabilityValues, isOwnAvailability, presenceText } from '../presence';
  import { locale } from '../i18n.svelte';
  interface Props {
    value: OwnAvailability;
    reachable: boolean;
    disabled?: boolean;
    onValueChange: (value: OwnAvailability) => Promise<boolean>;
  }
  let { value, reachable, disabled = false, onValueChange }: Props = $props();
  let selected = $state<string | null>(null);
  let pending = $state(false);
  const options = $derived(
    availabilityValues.map((status) => ({ value: status, label: presenceText(status, locale()) })),
  );
  $effect(() => {
    if (!pending) selected = value;
  });
  async function change(next: string | null) {
    if (!isOwnAvailability(next) || next === value || pending) return;
    pending = true;
    try {
      await onValueChange(next);
    } finally {
      selected = value;
      pending = false;
    }
  }
</script>

<div class="availability" data-reachable={reachable} data-availability={value}>
  <Select
    items={options}
    bind:value={selected}
    onValueChange={change}
    disabled={disabled || pending}
  >
    <SelectTrigger
      class="availability-trigger"
      aria-label={presenceText('availability', locale())}
      aria-description={presenceText('selected', locale())}
      aria-busy={pending}
    >
      <span class="availability-dot" aria-hidden="true"></span>
      <SelectValue class="availability-value" /><ChevronDown size={11} aria-hidden="true" />
    </SelectTrigger>
    <SelectContent class="popup availability-popup">
      {#each options as option (option.value)}
        <SelectItem value={option.value} class="availability-option">
          <span>{option.label}</span>
          {#if value === option.value}<Check size={13} aria-hidden="true" />{/if}
        </SelectItem>
      {/each}
    </SelectContent>
  </Select>
</div>

<style>
  .availability {
    min-width: 0;
    flex: 0 1 auto;
  }
  .availability :global(.availability-trigger) {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 24px;
    min-height: 24px;
    padding: 2px 5px;
    border: 1px solid transparent;
    border-radius: 5px;
    color: var(--text);
    font-size: 11px;
    font-weight: 500;
    white-space: nowrap;
    background: transparent;
  }
  .availability :global(.availability-trigger:hover) {
    background: var(--hover);
  }
  .availability :global(.availability-trigger:focus-visible) {
    outline: var(--focus-ring);
    outline-offset: -2px;
  }
  .availability :global(.availability-trigger[data-disabled]) {
    opacity: 0.6;
  }
  .availability :global(.availability-value) {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .availability-dot {
    width: 7px;
    height: 7px;
    border: 1px solid var(--muted);
    border-radius: 50%;
    flex-shrink: 0;
  }
  [data-reachable='true'][data-availability='available'] .availability-dot {
    background: var(--accent);
    border-color: var(--accent);
  }
  [data-reachable='true'][data-availability='busy'] .availability-dot,
  [data-reachable='true'][data-availability='do_not_disturb'] .availability-dot {
    background: var(--danger);
    border-color: var(--danger);
  }
  [data-reachable='true'][data-availability='away'] .availability-dot {
    background: var(--muted);
  }
  .availability :global(.availability-popup) {
    min-width: 170px;
    max-width: calc(100vw - 20px);
  }
  .availability :global(.availability-option) {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    min-height: 32px;
  }
</style>
