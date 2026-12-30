<script lang="ts">
  import { called } from '../lib/calls';
  import { nav } from '../lib/history.svelte';
  import { viewer } from '../lib/viewer.svelte';
  import Bits from './Bits.svelte';

  // Calls of one function, in the order of the trace. Those that were given and gave the same share a line. `at` is the call to point out.
  let { calls, at = -1 }: { calls: number[]; at?: number } = $props();
  const STEP = 20, M = $derived(viewer.M!), rows = $derived(called(M, calls));
  let most = $state(STEP), wide = $state(STEP);
  const visit = (i: number) => nav.visit(() => { if (viewer.small) viewer.panels = []; void viewer.go(i); });
  const more = 'rounded-md px-2 py-1 text-xs font-medium text-mut hover:bg-surface hover:text-ink pointer-coarse:py-2';
</script>

{#each rows.slice(0, most) as r (r.calls[0].i)}
  {const on = $derived(r.calls.some((c) => c.i === at))}
  {const one = $derived(r.calls.length === 1)}
  <div class="rounded-md {on ? 'bg-accent/12' : ''}">
    <button class="flex w-full gap-2 rounded-md px-2 py-1 font-mono text-xs leading-normal hover:bg-surface" title={r.full} aria-current={on && one ? 'location' : undefined} onclick={() => visit(r.calls[0].i)}>
      <span class="min-w-5 shrink-0 text-right tabular-nums {M.failed(r.calls[0].i) ? 'text-bad' : 'text-mut'}">{one ? r.calls[0].nth : '×' + r.calls.length}</span><span class="min-w-0 flex-1 wrap-anywhere"><Bits text={r.text} /></span>
    </button>
    {#if !one}
      <div class="flex flex-wrap items-center gap-0.5 pr-1 pb-1 pl-8 text-xs text-mut tabular-nums">
        {#each r.calls.slice(0, wide) as c (c.i)}<button class="min-w-6 rounded px-1.5 py-0.5 text-center hover:bg-surface hover:text-ink pointer-coarse:min-w-10 pointer-coarse:py-2 {c.i === at ? 'bg-accent/20 font-medium text-ink' : ''}" title="Go to call {c.nth} of {calls.length}" aria-label="Go to call {c.nth} of {calls.length}" aria-current={c.i === at ? 'location' : undefined} onclick={() => visit(c.i)}>{c.nth}</button>{/each}
        {#if r.calls.length > wide}<button class={more} onclick={() => (wide += 5 * STEP)}>{r.calls.length - wide} more</button>{/if}
      </div>
    {/if}
  </div>
{/each}
{#if rows.length > most}<button class={more} onclick={() => (most += 5 * STEP)}>{rows.slice(most).reduce((n, r) => n + r.calls.length, 0)} more</button>{/if}
