<script lang="ts">
  import { Button as SDKButton } from '@ui-sdk/svelte/button';
  import type { ComponentProps } from 'svelte';
  interface Props extends ComponentProps<typeof SDKButton> {
    variant?: 'primary' | 'secondary' | 'ghost' | 'danger';
    size?: 'sm' | 'icon';
  }
  let { variant = 'secondary', size = 'sm', class: className = '', ...rest }: Props = $props();
</script>

<SDKButton class={`button ${className}`} data-variant={variant} data-size={size} {...rest} />
