<script lang="ts">
  import { FolderOpen, Monitor, Moon, Settings2, Sun } from '@lucide/svelte';
  import { Popover } from 'bits-ui';
  import { viewer, type Theme } from '../lib/viewer.svelte';

  // What the page shows, how it looks, and opening another trace.
  let { onopen }: { onopen: () => void } = $props();
  let open = $state(false);
  const M = $derived(viewer.M!), pre = $derived(M.roots.filter((r) => M.setup[r]).length);
  const themes: { id: Theme; name: string; icon: typeof Sun }[] = [{ id: 'system', name: 'System', icon: Monitor }, { id: 'light', name: 'Light', icon: Sun }, { id: 'dark', name: 'Dark', icon: Moon }];
</script>

{#snippet flip(name: string, hint: string, on: boolean, change: () => void)}
  <button role="switch" aria-checked={on} class="flex w-full items-center gap-3 rounded-md px-2.5 py-1.5 hover:bg-raised" onclick={change}>
    <span class="min-w-0 flex-1"><span class="block font-medium">{name}</span><span class="block text-xs text-mut">{hint}</span></span>
    <span class="relative h-4.5 w-8 shrink-0 rounded-full transition-colors {on ? 'bg-accent' : 'bg-ink/20'}" aria-hidden="true"><span class="absolute top-0.5 left-0.5 size-3.5 rounded-full bg-bg transition-transform {on ? 'translate-x-3.5' : ''}"></span></span>
  </button>
{/snippet}

<Popover.Root bind:open>
  <Popover.Trigger class="grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink data-[state=open]:bg-raised data-[state=open]:text-ink" title="Options" aria-label="Options"><Settings2 size={16} /></Popover.Trigger>
  <Popover.Portal>
    <Popover.Content align="end" sideOffset={6} collisionPadding={8} class="pop z-50 w-80 max-w-[calc(100vw-16px)] rounded-xl border bg-bg p-1.5 shadow-pop">
      {@render flip('Explanations', "The agent's notes between the code", viewer.notes, () => viewer.toggleNotes())}
      {@render flip("Code that didn't run", 'Dimmed, where it would be', viewer.skip, () => viewer.toggleSkip())}
      {#if pre}{@render flip('Setup calls', `${pre} outside the request`, viewer.setup, () => viewer.toggleSetup())}{/if}
      <button class="flex w-full items-center gap-3 rounded-md px-2.5 py-1.5 hover:bg-raised" title="Choose which functions to hide" onclick={() => { open = false; viewer.showHidden(); }}>
        <span class="min-w-0 flex-1"><span class="block font-medium">Hide functions</span><span class="block text-xs text-mut">{viewer.reveal ? 'Hidden calls shown' : viewer.offs ? `${viewer.offs} ${viewer.offs === 1 ? 'function' : 'functions'} hidden` : 'None is hidden'}</span></span>
        <span class="text-xs text-mut">Choose…</span>
      </button>
      <div class="my-1.5 border-t"></div>
      <div class="flex items-center gap-3 px-2.5 py-1">
        <span class="flex-1 font-medium">Theme</span>
        <div class="flex rounded-md bg-raised p-0.5" role="group" aria-label="Theme">
          {#each themes as t (t.id)}<button class="grid h-7 w-8 place-items-center rounded {viewer.theme === t.id ? 'bg-bg text-ink shadow-sm' : 'text-mut hover:text-ink'}" title={t.name} aria-label={t.name} aria-pressed={viewer.theme === t.id} onclick={() => { viewer.theme = t.id; viewer.keepUi(); }}><t.icon size={14} /></button>{/each}
        </div>
      </div>
      <div class="my-1.5 border-t"></div>
      <button class="flex w-full items-center gap-2.5 rounded-md px-2.5 py-2 font-medium hover:bg-raised" onclick={() => { open = false; onopen(); }}><FolderOpen size={15} class="text-mut" />Open trace…</button>
    </Popover.Content>
  </Popover.Portal>
</Popover.Root>
