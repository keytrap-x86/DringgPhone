<script lang="ts">
  import { Switch, SwitchThumb } from '@ui-sdk/svelte/switch';
  import { Field, FieldLabel } from '@ui-sdk/svelte/field';
  import type { ComponentProps } from 'svelte';
  interface Props {
    checked?: boolean;
    label: string;
    disabled?: boolean;
    onCheckedChange?: ComponentProps<typeof Switch>['onCheckedChange'];
  }
  let { checked = $bindable(false), label, disabled = false, onCheckedChange }: Props = $props();
</script>

<Field class="switch-field">
  <FieldLabel>{label}</FieldLabel>
  <Switch class="switch" bind:checked {disabled} {onCheckedChange}
    ><SwitchThumb class="switch-thumb" /></Switch
  >
</Field>
