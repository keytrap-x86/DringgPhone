<script lang="ts">
  import { Check, Info, MoreHorizontal } from '@lucide/svelte';
  import { Tabs, TabsList, TabsTab, TabsPanel } from '@ui-sdk/svelte/tabs';
  import {
    Menu,
    MenuTrigger,
    MenuContent,
    MenuItem,
    MenuContextTrigger,
  } from '@ui-sdk/svelte/menu';
  import { Tooltip, TooltipTrigger, TooltipContent } from '@ui-sdk/svelte/tooltip';
  import { Checkbox, CheckboxIndicator } from '@ui-sdk/svelte/checkbox';
  import {
    Toast,
    ToastTitle,
    ToastDescription,
    ToastRegion,
    ToastClose,
    createToaster,
  } from '@ui-sdk/svelte/toast';
  import { onDestroy } from 'svelte';
  import Button from './ui/Button.svelte';
  import TextField from './ui/TextField.svelte';
  import SelectField from './ui/SelectField.svelte';
  import SwitchField from './ui/SwitchField.svelte';
  import Modal from './ui/Modal.svelte';
  let open = $state(false);
  let name = $state('Design review');
  let transport = $state('tls');
  let checked = $state(true);
  let remembered = $state(false);
  const toast = createToaster();
  onDestroy(() => toast.dismiss());
  const options = [
    { value: 'tls', label: 'TLS · encrypted' },
    { value: 'tcp', label: 'TCP' },
    { value: 'udp', label: 'UDP' },
  ];
</script>

<header class="page-header">
  <div>
    <p class="eyebrow">Interface library</p>
    <h1>Component showcase</h1>
    <p>Working controls from the DringgPhone design system.</p>
  </div>
  <span class="badge">UI SDK · Svelte 5</span>
</header>
<div class="page-content">
  <Tabs defaultValue="controls">
    <TabsList aria-label="Showcase sections"
      ><TabsTab value="controls">Controls</TabsTab><TabsTab value="patterns"
        >Interaction patterns</TabsTab
      ></TabsList
    >
    <TabsPanel value="controls">
      <div class="stack">
        <section class="panel stack">
          <h2>Actions</h2>
          <p class="muted">Compact actions keep the phone's everyday tools close at hand.</p>
          <div class="row">
            <Button
              variant="primary"
              onclick={() =>
                toast.success('Preview action completed', {
                  description: 'This showcase does not change your phone settings.',
                })}>Primary action</Button
            ><Button>Secondary</Button><Button variant="ghost">Quiet action</Button><Button
              variant="danger">Destructive</Button
            ><Tooltip
              ><TooltipTrigger class="button" aria-label="About the showcase"
                ><Info aria-hidden="true" /></TooltipTrigger
              ><TooltipContent class="tooltip">A live component preview</TooltipContent></Tooltip
            >
          </div>
        </section>
        <section class="panel stack">
          <h2>Fields & preferences</h2>
          <div class="form-grid">
            <TextField label="Preview display name" bind:value={name} /><SelectField
              label="Preview transport"
              bind:value={transport}
              {options}
            />
          </div>
          <SwitchField label="Preview incoming call notifications" bind:checked /><label class="row"
            ><Checkbox bind:checked={remembered}
              ><CheckboxIndicator><Check aria-hidden="true" /></CheckboxIndicator></Checkbox
            >Remember this preview choice</label
          >
        </section>
      </div>
    </TabsPanel>
    <TabsPanel value="patterns">
      <div class="stack">
        <section class="panel stack">
          <h2>Focused tasks</h2>
          <p class="muted">Dialogs contain a single task. Escape dismisses the panel.</p>
          <div class="row">
            <Button onclick={() => (open = true)}>Open preview dialog</Button><Menu
              onAction={(value) => toast(`Preview: ${value}`)}
              ><MenuTrigger class="button" aria-label="Preview actions"
                ><MoreHorizontal aria-hidden="true" />Actions</MenuTrigger
              ><MenuContent class="popup"
                ><MenuItem value="Edit label">Edit label</MenuItem><MenuItem value="Copy extension"
                  >Copy extension</MenuItem
                ></MenuContent
              ></Menu
            >
          </div>
        </section>
        <Menu onAction={(value) => toast(`Context preview: ${value}`)}
          ><MenuContextTrigger class="panel stack" tabindex={0}
            ><h2>Context actions</h2>
            <p class="muted">
              Right-click this surface, or focus it and press Shift+F10.
            </p></MenuContextTrigger
          ><MenuContent class="popup"
            ><MenuItem value="Call contact">Call contact</MenuItem><MenuItem value="View details"
              >View details</MenuItem
            ></MenuContent
          ></Menu
        >
      </div>
    </TabsPanel>
  </Tabs>
</div>
<Modal
  bind:open
  title="Preview dialog"
  description="A focused surface with keyboard navigation and managed focus."
>
  <div class="stack">
    <TextField label="Dialog preview name" bind:value={name} />
    <div class="row">
      <Button onclick={() => (open = false)}>Cancel preview</Button><Button
        variant="primary"
        onclick={() => {
          open = false;
          toast.success('Preview saved');
        }}>Save preview</Button
      >
    </div>
  </div>
</Modal>
<ToastRegion toaster={toast} aria-label="Showcase notifications" data-agent-hidden
  ><Toast class="toast"
    ><ToastTitle /><ToastDescription /><ToastClose
      class="button"
      data-variant="ghost"
      aria-label="Dismiss preview notification">Dismiss</ToastClose
    ></Toast
  ></ToastRegion
>
