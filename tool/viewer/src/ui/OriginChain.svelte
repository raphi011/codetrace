<script lang="ts">
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import CircleHelp from '@lucide/svelte/icons/circle-question-mark';
  import { chain, file, how, real, role } from '../lib/origins';
  import type { Origin } from '../lib/types';
  import { cut, tidy } from '../lib/values';
  import { viewer } from '../lib/viewer.svelte';
  import Bits from './Bits.svelte';
  import OriginChain from './OriginChain.svelte';

  // Steps from a value back to its inputs, the newest first. Where several values went into one, each has a chain of its own.
  // In a branch, the button above already has the first value.
  let { root, depth = 0 }: { root: number; depth?: number } = $props();
  const PAGE = 24;
  const M = $derived(viewer.M!), O = $derived(M.T.origin), way = $derived(chain(M, root));
  let most = $state(PAGE), picked = $state.raw<Record<number, boolean>>({});
  const links = $derived(way.links.slice(0, most));
  // The first branches are open, so that a short way shows all of itself.
  const open = (k: number) => picked[k] ?? (depth < 2 && way.links.length < 12);
  const ends = (k: number) => !real(O.steps[k]);
</script>

{#snippet place(x: Origin)}
  {const f = $derived(file(M, x)), text = $derived(`${f.split('/').pop()}:${x.l}${x.r ? `, round ${x.r}` : ''}`)}
  {#if f && x.l}<button class="font-mono text-xs text-accent underline-offset-3 hover:underline pointer-coarse:py-1" title={x.c < 0 ? 'Show it in its file' : `Go to ${f}:${x.l} in this call`} onclick={() => (x.c < 0 ? viewer.show({ file: f, line: x.l! }) : viewer.go(x.c, x.k === 'in' ? undefined : x.k === 'out' ? 'ret' : x.l, x.q))}>{text}</button>{/if}
{/snippet}

{#snippet said(x: Origin, named = false)}
  {#if real(x)}
    {#if !named}<div class="font-mono text-[13px] leading-normal wrap-anywhere"><span class="font-semibold">{x.n}</span>{#if x.v}<span class="text-mut">{' = '}</span><Bits text={cut(tidy(x.v), 120)} />{/if}</div>{/if}
    <div class="text-xs leading-normal text-mut">{role(M, x)} · {@render place(x)}</div>
    {#if how(M, x)}<div class="mt-0.5 font-mono text-xs leading-normal wrap-anywhere text-mut"><span class="mr-1 font-sans">by</span>{how(M, x)}</div>{/if}
    {#if x.w}<div class="mt-0.5 text-xs leading-normal text-mut">{x.w[0].toUpperCase() + x.w.slice(1)}.</div>{/if}
  {:else if x.k === 'unknown'}
    <div class="rounded-md border border-dashed border-warn/50 px-2.5 py-1.5 text-[13px] leading-normal"><CircleHelp size={14} class="mr-1 inline align-[-2px] text-warn" aria-hidden="true" /><span class="font-semibold text-warn">Unknown</span>: {x.w}. {@render place(x)}</div>
  {:else}
    <div class="text-[13px] leading-normal">{#if x.n || x.v}<span class="font-mono wrap-anywhere">{#if x.n}{x.n}{#if x.v}<span class="text-mut">{' = '}</span>{/if}{/if}{#if x.v}<Bits text={cut(x.v, 120)} />{/if}</span>{/if} <span class="text-xs text-mut">{role(M, x)} · {@render place(x)}</span></div>
    {#if x.w}<div class="text-xs leading-normal text-mut">{x.w[0].toUpperCase() + x.w.slice(1)}.</div>{/if}
  {/if}
{/snippet}

{#snippet branch(k: number)}
  {const x = $derived(O.steps[k])}
  <li>
    {#if ends(k)}<div class="py-1 pl-[18px]">{@render said(x)}</div>
    {:else}
      <button class="flex w-full items-center gap-1 rounded py-1 text-left hover:bg-surface" aria-expanded={open(k)} onclick={() => (picked = { ...picked, [k]: !open(k) })}>
        <ChevronRight size={14} class="shrink-0 text-mut transition-transform duration-150 motion-reduce:transition-none {open(k) ? 'rotate-90' : ''}" aria-hidden="true" />
        <span class="min-w-0 truncate font-mono text-[13px]">{x.n}{#if x.v}<span class="text-mut">{' = '}</span><Bits text={cut(tidy(x.v), 60)} />{/if}</span>
      </button>
      {#if open(k)}<div class="ml-[6.5px] border-l pb-1 pl-3"><OriginChain root={k} depth={depth + 1} /></div>{/if}
    {/if}
  </li>
{/snippet}

<ol>
  {#each links as l, j (l.i)}
    <li class="relative pb-2.5 pl-4 last:pb-0">
      <span aria-hidden="true" class="absolute top-[7px] left-0 size-[7px] rounded-full {l.x.k === 'unknown' ? 'bg-warn' : real(l.x) ? 'bg-mut' : 'bg-accent'}"></span>
      {#if j < links.length - 1}<span aria-hidden="true" class="absolute top-[17px] bottom-[-5px] left-[3px] w-px bg-line"></span>{/if}
      {@render said(l.x, depth > 0 && !j)}
      {#if l.x.d && (j || depth)}<div class="mt-0.5 text-xs leading-normal text-mut">This is about the whole. What is in it can have been changed since.</div>{/if}
      {#each l.x.m || [] as k (k)}
        <div class="mt-1.5 rounded-md border border-dashed px-2.5 py-1.5"><div class="text-xs font-semibold text-mut">Same value, not proven</div>{@render said({ ...O.steps[k], h: '', w: '', s: [] })}</div>
      {/each}
      {#if l.sides.length}<ul class="mt-1" aria-label="What else went into it">{#each l.sides as k (k)}{@render branch(k)}{/each}</ul>{/if}
    </li>
  {/each}
</ol>
{#if way.links.length > most}<button class="ml-4 text-xs text-accent hover:underline" onclick={() => (most += 100)}>Show {Math.min(100, way.links.length - most)} more steps</button>
{:else if way.split.length}<p class="mt-1 ml-4 text-xs text-mut">Made of {way.split.length}:</p><ul class="ml-3" aria-label="What it was made of">{#each way.split as k (k)}{@render branch(k)}{/each}</ul>{/if}
