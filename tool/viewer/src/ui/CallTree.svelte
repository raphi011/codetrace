<script lang="ts">
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import BookOpen from '@lucide/svelte/icons/book-open';
  import { onMount } from 'svelte';
  import { VList, type VListHandle } from 'virtua/svelte';
  import { call } from '../lib/context';
  import { enlarge } from '../lib/enlarge.svelte';
  import { nav } from '../lib/history.svelte';
  import { viewer } from '../lib/viewer.svelte';
  import { shared, threw } from '../lib/words';
  import Add from './Add.svelte';
  import Bits from './Bits.svelte';
  import Enlarge from './Enlarge.svelte';
  import Foreign from './Foreign.svelte';

  // Every call as a table: what it was given and what it returned.
  const M = $derived(viewer.M!), small = $derived(viewer.small);
  const rows = $derived.by(() => {
    const out: { i: number; open: boolean; has: boolean }[] = [], gone = viewer.gone;
    const walk = (i: number) => {
      const kids = M.kids[i].filter((k) => !gone[k]), open = !(viewer.shut[i] ?? !!viewer.folded[M.pkg(i)]);
      out.push({ i, open, has: kids.length > 0 }); if (open) kids.forEach(walk);
    };
    M.roots.filter((r) => !gone[r]).forEach(walk); return out;
  });
  // One width for all levels, narrower in a deep trace.
  const step = $derived(Math.max(small ? 3 : 5, Math.min(16, (small ? 90 : 230) / Math.max(1, M.maxDepth))));
  const lead = 'w-[clamp(300px,40%,620px)]';

  let list: VListHandle | undefined = $state();
  onMount(() => { const at = rows.findIndex((r) => r.i === viewer.sel); if (at > 0) list?.scrollToIndex(at, { align: 'center' }); });
  onMount(() => nav.keep('calls', { save: () => list?.getScrollOffset(), restore: (y: number) => list?.scrollTo(y) }));
</script>

<main class="relative flex min-w-0 flex-1 flex-col" {@attach enlarge.pane({ name: 'Call tree', shows: ['at'] })}>
  {#if small}<Enlarge class="absolute top-1 right-12 z-10 bg-bg" />{:else}
    <div class="flex shrink-0 overflow-hidden border-b bg-surface text-[13px] leading-8 text-mut [scrollbar-gutter:stable]"><span class="{lead} shrink-0 pl-10">Call</span><span class="min-w-0 flex-1">Given</span><span class="w-1/4 max-w-72 shrink-0">Returned</span><span class="grid w-11 shrink-0 place-items-center"><Enlarge /></span></div>
  {/if}
  <VList bind:this={list} data={rows} getKey={(r) => r.i} class="min-h-0 flex-1 [scrollbar-gutter:stable]" style="padding-block: 6px 60px">
    {#snippet children(r)}
      {const i = $derived(r.i)}
      {const n = $derived(M.T.nodes[i])}
      {const risk = $derived(M.risky(i))}
      {const on = $derived(viewer.sel === i)}
      {const out = $derived(n.panic ? threw(M, i, 80) : M.outs(i, 80))}
      {const tag = $derived([n.bg ? 'in the background' : n.go ? shared(M, i) || 'in parallel' : '', risk ? 'possible problem' : '', n.rest?.length ? `+ ${n.rest.reduce((a, x) => a + x.n, 0)} calls only counted` : ''].filter(Boolean).join(', '))}
      <div class="group relative flex items-stretch {on ? 'bg-accent/10 before:absolute before:inset-y-0 before:left-0 before:w-[3px] before:bg-accent' : 'hover:bg-surface'}">
        <div class="flex min-w-0 items-stretch pl-3 {small ? 'shrink-0' : lead + ' shrink-0'}">
          {#each { length: M.depth[i] }}<span aria-hidden="true" class="shrink-0 border-l" style:width="{step}px"></span>{/each}
          <button class="grid w-7 shrink-0 place-items-center text-mut hover:text-ink {r.has ? '' : 'invisible'} {small ? 'h-8' : ''}" aria-label="{r.open ? 'Collapse' : 'Expand'} {M.label(i)}" aria-expanded={r.open} onclick={() => (viewer.shut = { ...viewer.shut, [i]: r.open })}><ChevronRight size={14} class="transition-transform duration-150 motion-reduce:transition-none {r.open ? 'rotate-90' : ''}" aria-hidden="true" /></button>
          {#if !small}
            <button class="flex min-w-0 flex-1 items-center gap-2 pr-4" onclick={() => viewer.look(i)}>{@render name(i, tag, risk)}</button>
          {/if}
        </div>
        {#if small}
          <button class="min-w-0 flex-1 py-1.5" onclick={() => viewer.look(i)}>
            <span class="flex items-center gap-2">{@render name(i, tag, risk)}</span>
            <span class="block truncate font-mono text-xs leading-5"><Bits text={M.args(i, 60)} /></span>
            {#if out}<span class="block truncate font-mono text-xs leading-5 {M.failed(i) ? 'text-bad' : ''}">→ {out}</span>{/if}
          </button>
        {:else}
          <button tabindex="-1" class="flex h-8 min-w-0 flex-1 items-center font-mono text-[13px]" onclick={() => viewer.look(i)}>
            <span class="min-w-0 flex-1 truncate pr-4"><Bits text={M.args(i, 60)} /></span>
          </button>
          <button tabindex="-1" class="h-8 w-1/4 max-w-72 shrink-0 truncate font-mono text-[13px]" onclick={() => viewer.look(i)}>{#if M.failed(i)}<span class="font-medium text-bad">{out}</span>{:else}<Bits text={out} />{/if}</button>
        {/if}
        <Add what={() => call(i)} name={M.label(i)} class="self-center {small ? '' : 'absolute right-11 bg-bg opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100'}" />
        <button class="grid w-11 shrink-0 place-items-center text-mut hover:text-ink {small ? '' : 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100'} {on ? 'opacity-100' : ''}" title="Read from here" aria-label="Read from {M.label(i)}" onclick={() => viewer.go(i)}><BookOpen size={15} aria-hidden="true" /></button>
      </div>
    {/snippet}
  </VList>
</main>

{#snippet name(i: number, tag: string, risk: boolean)}
  <span class="size-2 shrink-0 rounded-full" style:background={M.hueOf(i)} aria-hidden="true"></span>
  <span class="min-w-0 truncate font-mono text-[13px] font-medium" title={M.label(i)}>{M.label(i)}</span>
  {#if tag}<span class="shrink-0 text-xs {risk ? 'text-warn' : 'text-mut'}">{tag}</span>{/if}<Foreign file={M.fn(i).file} from={M.fn(i).line} to={M.fn(i).end} short />
{/snippet}
