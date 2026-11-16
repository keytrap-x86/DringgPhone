<script lang="ts">
  import {
    Dialog,
    DialogContent,
    DialogTitle,
    DialogDescription,
    DialogClose,
  } from '@ui-sdk/svelte/dialog';
  import type { Snippet } from 'svelte';
  interface Props {
    open?: boolean;
    busy?: boolean;
    title: string;
    description?: string;
    children?: Snippet;
    footer?: Snippet;
  }
  let {
    open = $bindable(false),
    busy = false,
    title,
    description,
    children,
    footer,
  }: Props = $props();
</script>

<Dialog
  bind:open
  onOpenChange={(next, details) => {
    if (!next && busy) details.cancel();
  }}
>
  <DialogContent class="modal" aria-busy={busy}>
    <div class="modal-header">
      <div class="row modal-heading">
        <DialogTitle>{title}</DialogTitle><DialogClose
          disabled={busy}
          class="button"
          data-variant="ghost"
          aria-label={`Close ${title}`}>×</DialogClose
        >
      </div>
      {#if description}<DialogDescription class="muted">{description}</DialogDescription>{/if}
    </div>
    <div class="modal-body">{@render children?.()}</div>
    {#if footer}<div class="modal-footer">{@render footer()}</div>{/if}
  </DialogContent>
</Dialog>
