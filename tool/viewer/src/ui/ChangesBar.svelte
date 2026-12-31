<script lang="ts">
  import { ArrowLeft } from '@lucide/svelte';
  import type { When } from '../lib/changes.svelte';
  import { viewer } from '../lib/viewer.svelte';

  // Which recording of the changes is open, the way back, and its other side.
  const walk = $derived(viewer.walk!), t = $derived(walk.C.tests![walk.test]);
  const sides: [When, string][] = [[0, 'Before'], [1, 'After']];
</script>

<nav aria-label="Changes" class="flex h-10 shrink-0 items-center gap-2 border-b bg-surface px-2 text-[13px] sm:gap-3 sm:px-3">
  <button class="flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 font-medium hover:bg-raised" title="All changes (Escape)" onclick={() => walk.leave()}><ArrowLeft size={15} aria-hidden="true" />{viewer.small ? 'All' : 'All changes'}</button>
  {#if viewer.w >= 700}<span class="min-w-0 truncate text-mut">{walk.C[walk.when ? 'head' : 'base'].name}</span>{/if}
  <span class="flex-1"></span>
  <span role="status" class="min-w-0 truncate text-warn" title="Which call this was in the other run isn't known, or it isn't there">{walk.lost ? (viewer.small ? 'No match' : "That call has no match in this run, so this is the run's start") : ''}</span>
  <div class="flex shrink-0 rounded-md bg-raised p-0.5" role="group" aria-label="Run">
    {#each sides as [when, name] (when)}<button class="h-6 rounded px-2.5 font-medium disabled:opacity-40 {walk.when === when ? 'bg-bg text-ink shadow-sm' : 'text-mut hover:text-ink'}" aria-pressed={walk.when === when} disabled={!walk.C.runs[walk.test][when]} title={t.missing[when] || undefined} onclick={() => walk.swap(when)}>{name}</button>{/each}
  </div>
</nav>
