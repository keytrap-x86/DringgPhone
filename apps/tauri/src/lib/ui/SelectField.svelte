<script lang="ts">
  import {
    Select,
    SelectTrigger,
    SelectValue,
    SelectContent,
    SelectItem,
  } from '@ui-sdk/svelte/select';
  import { Field, FieldLabel } from '@ui-sdk/svelte/field';
  import type { ChangeDetails } from '@ui-sdk/core';
  import type { SelectValueChangeReason } from '@ui-sdk/core/select';
  interface Props {
    label?: string;
    value?: string;
    options: { value: string; label: string }[];
    disabled?: boolean;
    onValueChange?: (value: string | null, details: ChangeDetails<SelectValueChangeReason>) => void;
    'aria-label'?: string;
  }
  let {
    label,
    value = $bindable(''),
    options,
    disabled = false,
    'aria-label': ariaLabel,
    onValueChange,
  }: Props = $props();
</script>

<Field class="field">
  {#if label}<FieldLabel>{label}</FieldLabel>{/if}
  <Select
    items={options}
    {value}
    onValueChange={(next, details) => {
      value = next ?? '';
      onValueChange?.(next, details);
    }}
    {disabled}
  >
    <SelectTrigger class="input select-trigger" aria-label={ariaLabel}
      ><SelectValue class="select-value" /> <span aria-hidden="true">⌄</span></SelectTrigger
    >
    <SelectContent class="popup select-popup">
      {#each options as option (option.value)}<SelectItem value={option.value}
          >{option.label}</SelectItem
        >{/each}
    </SelectContent>
  </Select>
</Field>
