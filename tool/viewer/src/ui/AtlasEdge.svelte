<script lang="ts">
  import { atlas, count, type AEdge } from '../lib/atlas.svelte';
  import { plain } from '../lib/markdown';
  import AtlasProof from './AtlasProof.svelte';

  // A call from one function to another, with the calls in recordings that prove it, and what isn't sure about each.
  let { e, show }: { e: AEdge; show: 'from' | 'to' | 'both' } = $props();
  const A = atlas!, name = (i: number) => plain(A.D.fns[i].name), task = A.D.lang.task || 'task';
  const how = (p: AEdge['seen'][number]) => [p.line ? 'line ' + p.line : '', p.via ? 'through ' + plain(p.via) : !p.line && e.from >= 0 ? 'code that isn’t recorded can be in between' : '', p.go ? 'started as a ' + task : '', p.n > 1 || p.counted ? count(p.n, 'time') + (p.counted ? ', counted and not recorded' : '') : ''].filter(Boolean).join(', ');
</script>

{#snippet fn(i: number)}{#if i < 0}<span class="text-[13px]">Outside: a test, or code that isn’t recorded</span>{:else}<button class="font-mono text-[13px] wrap-anywhere hover:text-accent hover:underline" onclick={() => A.show(i)}>{name(i)}</button>{/if}{/snippet}

<span class="block {e.old ? 'opacity-70' : ''}">{#if show !== 'to'}{@render fn(e.from)}{/if}{#if show === 'both'}<span class="mx-1.5 text-[13px] text-mut">calls</span>{/if}{#if show !== 'from'}{@render fn(e.to)}{/if}</span>
{#each e.seen.slice(0, 2) as p}<span class="flex flex-wrap items-baseline gap-x-2 leading-relaxed"><AtlasProof recording={p.recording} call={p.call} old={p.old} /><span class="text-xs text-mut">{how(p)}</span></span>{/each}
{#if e.in > new Set(e.seen.slice(0, 2).map((p) => p.recording)).size}<span class="text-xs text-mut">{count(e.in, 'recording')} have it</span>{/if}
