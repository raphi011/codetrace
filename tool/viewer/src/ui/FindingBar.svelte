<script lang="ts">
  import { ArrowLeft, ChevronLeft, ChevronRight } from '@lucide/svelte';
  import { viewer } from '../lib/viewer.svelte';
  import { held, kindOf, type Run } from '../lib/review.svelte';

  // Which finding is open, the way to the others, and which of its runs is being read.
  const desk = $derived(viewer.review!), f = $derived(desk.finding!), n = $derived(desk.good.length);
  const runs: [Run, string][] = [['', 'As it is'], ['after', 'With the fix']];
  const step = 'grid size-7 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink aria-disabled:cursor-default aria-disabled:opacity-35 aria-disabled:hover:bg-transparent';
</script>

<nav aria-label="Findings" class="flex h-10 shrink-0 items-center gap-2 border-b bg-surface px-2 text-[13px] sm:gap-3 sm:px-3">
  <button class="flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 font-medium hover:bg-raised" title="All findings (Escape)" onclick={() => desk.leave()}><ArrowLeft size={15} aria-hidden="true" />{viewer.small ? 'All' : 'All findings'}</button>
  <div class="flex shrink-0 items-center">
    <button class={step} aria-disabled={desk.at < 1} title="Previous finding ([)" aria-label="Previous finding" onclick={() => desk.next(-1)}><ChevronLeft size={16} aria-hidden="true" /></button>
    <span class="px-1 text-mut tabular-nums">{desk.at + 1} of {n}</span>
    <button class={step} aria-disabled={desk.at >= n - 1} title="Next finding (])" aria-label="Next finding" onclick={() => desk.next(1)}><ChevronRight size={16} aria-hidden="true" /></button>
  </div>
  {#if viewer.w >= 900}<span class="min-w-0 truncate text-mut">{kindOf(f)}. {held(f.proof)}</span>{/if}
  <span class="flex-1"></span>
  {#if viewer.view === 'read' || viewer.view === 'calls'}
    {#if f.proof.after?.length}
      <div class="flex shrink-0 rounded-md bg-raised p-0.5" role="group" aria-label="Run">
        {#each runs as [run, name] (run)}<button class="h-6 rounded px-2.5 font-medium {desk.run === run ? 'bg-bg text-ink shadow-sm' : 'text-mut hover:text-ink'}" aria-pressed={desk.run === run} onclick={() => desk.swap(run)}>{name}</button>{/each}
      </div>
    {:else}<span class="shrink-0 text-mut">No fix was run</span>{/if}
  {/if}
</nav>
