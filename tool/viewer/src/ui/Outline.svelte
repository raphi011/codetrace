<script lang="ts">
  import { VList, type VListHandle } from 'virtua/svelte';
  import { viewer } from '../lib/viewer.svelte';

  // The calls in order. Long runs of the same call shrink to the first, the current and the last one.
  type Item = { i: number; n: number };
  const M = $derived(viewer.M!);
  const runs = $derived.by(() => {
    const o: { key: string; of: number[] }[] = [];
    for (const i of viewer.line) { const n = M.T.nodes[i], key = n.fn + ':' + n.up, g = o[o.length - 1]; if (g && g.key === key) g.of.push(i); else o.push({ key, of: [i] }); }
    return o;
  });
  const items = $derived(runs.flatMap((g): Item[] => (g.of.length < 7 ? g.of.map((i) => ({ i, n: 0 })) : g.of.flatMap((i, x) => (x === 0 || x === g.of.length - 1 || i === viewer.act ? [{ i, n: 0 }] : x === 1 ? [{ i, n: g.of.length }] : [])))));
  const indent = $derived(Math.max(5, Math.min(12, 130 / (M.maxDepth + 1))));
  const base = $derived(viewer.setup ? 0 : M.depth[M.main]);
  let list = $state<VListHandle>();
  $effect(() => {
    const k = items.findIndex((o) => o.i === viewer.act && !o.n); if (k < 0 || !list) return;
    const y = list.getItemOffset(k), from = list.getScrollOffset(), h = list.getViewportSize();
    if (!h || y < from + 28 || y > from + h - 56) list.scrollToIndex(k, { align: h ? 'nearest' : 'center', offset: h ? (y < from + 28 ? -56 : 56) : 0 });
  });
</script>

<nav aria-label="Calls in order" class="h-full">
  <VList bind:this={list} data={items} getKey={(o) => (o.n ? 'n' : '') + o.i} itemSize={26} class="py-2">
    {#snippet children(o)}
      {const on = $derived(o.i === viewer.act && !o.n)}
      <button class="relative flex h-[26px] w-full items-center gap-2 pr-2 transition-colors {on ? 'bg-accent/12' : 'hover:bg-raised'}" style:padding-left="{12 + (M.depth[o.i] - base) * indent}px" title={M.label(o.i)} aria-current={on ? 'true' : undefined}
        onclick={() => viewer.go(o.i)} onpointerenter={() => (viewer.hover = o.i)} onpointerleave={() => (viewer.hover = -1)}>
        {#if on}<span class="absolute inset-y-0 left-0 w-0.5 bg-accent" aria-hidden="true"></span>{/if}
        {#if o.n}<span class="truncate pl-3.5 text-[12px] text-mut">{o.n} calls in a row</span>
        {:else}<span class="size-1.5 shrink-0 rounded-[2px]" style:background={M.hueOf(o.i)} aria-hidden="true"></span><span class="truncate font-mono text-[12px] {on ? 'font-semibold' : ''} {M.failed(o.i) ? 'text-bad' : on ? 'text-ink' : 'text-ink/80'}">{M.label(o.i).replace(/^\w+\./, '')}</span>{/if}
      </button>
    {/snippet}
  </VList>
</nav>
