<script lang="ts">
  import Box from '@lucide/svelte/icons/box';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import FileCode from '@lucide/svelte/icons/file-code';
  import ListOrdered from '@lucide/svelte/icons/list-ordered';
  import SquareStack from '@lucide/svelte/icons/square-stack';
  import { viewer, type Tab } from '../lib/viewer.svelte';

  // The edge of the sidebar, which stays when it's collapsed: a tab for each thing it can show. On a narrow page it lies below.
  let { flat }: { flat: boolean } = $props();
  const tabs = $derived<{ id: Tab; name: string; tip: string; icon: typeof EyeOff }[]>([
    ...(viewer.view === 'read' ? [{ id: 'values' as const, name: 'Values', tip: 'What the current call was given and returned (v)', icon: SquareStack }] : []),
    { id: 'code', name: 'Code', tip: viewer.opened.length ? 'The code you opened last' : 'The current function in its file', icon: FileCode },
    { id: 'calls', name: 'Calls', tip: 'All calls of the current function', icon: ListOrdered },
    { id: 'objects', name: 'Objects', tip: 'Follow one object through the run', icon: Box },
    { id: 'hiding', name: 'Hidden', tip: 'Choose which functions to hide', icon: EyeOff },
  ]);
</script>

<div role="group" aria-label="Sidebar" class="flex shrink-0 gap-1 bg-surface p-1 {flat ? 'h-10 overflow-x-auto border-t' : 'w-9 flex-col border-l'}">
  {#each tabs as t (t.id)}
    {const on = $derived(viewer.tab === t.id)}
    <button class="relative flex items-center gap-1.5 rounded-md text-xs font-medium whitespace-nowrap transition-colors hover:bg-raised hover:text-ink {flat ? 'grow justify-center px-2' : 'w-7 pt-2.5 pb-2.5 [writing-mode:vertical-rl]'} {on ? 'bg-raised text-ink' : 'text-mut'}" title={on ? 'Collapse the sidebar' : t.tip} aria-pressed={on} onclick={() => viewer.toTab(t.id)}>
      {#if on}<span class="absolute bg-accent {flat ? 'inset-x-1 -top-1 h-0.5' : 'top-1 bottom-1 -left-1 w-0.5'}" aria-hidden="true"></span>{/if}
      <t.icon size={14} class="shrink-0" aria-hidden="true" />{t.name}
    </button>
  {/each}
</div>
