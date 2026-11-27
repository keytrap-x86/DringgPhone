<script lang="ts">
  import { onMount } from 'svelte';
  import { isTauri } from '@tauri-apps/api/core';
  import { getCurrentWindow } from '@tauri-apps/api/window';
  import Button from './ui/Button.svelte';
  interface Props {
    title?: string;
  }
  let { title = 'DringgPhone' }: Props = $props();
  let mac = $state(typeof navigator !== 'undefined' && /Mac/.test(navigator.platform));
  let focused = $state(true);
  let error = $state('');
  async function act(action: 'close' | 'minimize' | 'maximize') {
    if (!isTauri()) {
      error = 'Window controls are available in the desktop app.';
      return;
    }
    try {
      const window = getCurrentWindow();
      if (action === 'close') await window.close();
      if (action === 'minimize') await window.minimize();
      if (action === 'maximize') {
        if (mac) await window.setFullscreen(!(await window.isFullscreen()));
        else await window.toggleMaximize();
      }
      error = '';
    } catch {
      error = 'The window action could not be completed.';
    }
  }
  onMount(() => {
    if (!isTauri()) return;
    let disposed = false;
    let unlisten: (() => void) | undefined;
    getCurrentWindow()
      .onFocusChanged(({ payload }) => (focused = payload))
      .then((stop) => {
        if (disposed) stop();
        else unlisten = stop;
      })
      .catch(() => (error = 'Window focus could not be observed.'));
    return () => {
      disposed = true;
      unlisten?.();
    };
  });
</script>

<div class="window-chrome" class:mac class:unfocused={!focused}>
  {#if mac}<div class="traffic-lights">
      <Button
        size="icon"
        class="traffic close"
        aria-label="Close window"
        onclick={() => act('close')}><span>×</span></Button
      >
      <Button
        size="icon"
        class="traffic minimize"
        aria-label="Minimize window"
        onclick={() => act('minimize')}><span>−</span></Button
      >
      <Button
        size="icon"
        class="traffic maximize"
        aria-label="Toggle fullscreen"
        onclick={() => act('maximize')}><span>+</span></Button
      >
    </div>{/if}
  <div
    class="window-drag"
    role="presentation"
    data-tauri-drag-region
    ondblclick={() => act('maximize')}
  >
    <span data-tauri-drag-region>{title}</span>
  </div>
  {#if !mac}<div class="window-controls">
      <Button
        size="icon"
        variant="ghost"
        aria-label="Minimize window"
        onclick={() => act('minimize')}>−</Button
      >
      <Button
        size="icon"
        variant="ghost"
        aria-label="Toggle maximized window"
        onclick={() => act('maximize')}>□</Button
      >
      <Button
        size="icon"
        variant="ghost"
        class="window-close"
        aria-label="Close window"
        onclick={() => act('close')}>×</Button
      >
    </div>{/if}
</div>
{#if error}<div class="chrome-error" role="status">{error}</div>{/if}
