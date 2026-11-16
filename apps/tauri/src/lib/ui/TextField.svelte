<script lang="ts">
  import { Input } from '@ui-sdk/svelte/input';
  import { Field, FieldLabel } from '@ui-sdk/svelte/field';
  import type { ComponentProps } from 'svelte';
  interface Props extends ComponentProps<typeof Input> {
    label?: string;
  }
  let { label, value = $bindable(''), class: className = '', ...rest }: Props = $props();
</script>

<Field class="field">
  {#if label}<FieldLabel>{label}</FieldLabel>{/if}
  <Input
    class={`input ${className}`}
    bind:value
    data-agent-secret={rest.type === 'password' ? true : undefined}
    {...rest}
  />
</Field>
