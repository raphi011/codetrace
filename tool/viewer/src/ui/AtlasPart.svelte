<script lang="ts">
  import { atlas, count, type Unit } from '../lib/atlas.svelte';
  import { plain } from '../lib/markdown';
  import AtlasBar from './AtlasBar.svelte';
  import AtlasList from './AtlasList.svelte';
  import AtlasMap from './AtlasMap.svelte';

  // One folder, package or file: what is around it, its parts, and its functions.
  let { unit: u }: { unit: Unit } = $props();
  const A = atlas!, D = A.D, own = $derived(u.kind === 'package' ? D.pkgs[+u.id.slice(1)] : null), outside = $derived(u.fns.filter((f) => A.callers(f).some((e) => e.from < 0 && !e.old)).length);
  const sides = $derived([{ name: 'Called by', of: A.around(u, false), none: 'No recording has a call from another package.' }, { name: 'Calls', of: A.around(u, true), none: 'No recording has a call into another package.' }]);
</script>

<h1 class="font-mono text-[22px] leading-tight font-semibold sm:text-[26px] wrap-anywhere">{plain(own?.path ?? u.name)}</h1>
{#if own?.doc}<p class="mt-2 max-w-[75ch] leading-relaxed text-pretty">{plain(own.doc)}</p>{/if}
<div class="mt-3 flex items-center gap-3 text-[13px] text-mut"><AtlasBar fns={u.fns} class="h-2 w-40" />{u.kind === 'folder' ? count(u.pkgs, 'package') + ', ' : ''}{count(u.fns.length, 'function')}</div>

<div class="mt-6 grid gap-x-8 gap-y-5 sm:grid-cols-2">
  {#each sides as s (s.name)}
    <section><h2 class="font-semibold">{s.name}{#if s.of.length}<span class="ml-1.5 font-normal text-mut">{count(s.of.length, 'package')}</span>{/if}</h2>
      {#if s.name === 'Called by' && outside}<p class="mt-1 text-[13px] text-mut">{count(outside, 'function is', 'functions are')} called from outside, such as by a test.</p>{/if}
      {#if s.of.length}<ul class="mt-1.5 max-h-56 overflow-y-auto">{#each s.of as o (o.unit.id)}<li class="flex items-baseline gap-2 border-t py-1"><button class="min-w-0 flex-1 text-left font-mono text-[13px] wrap-anywhere hover:text-accent hover:underline" onclick={() => A.go(o.unit.id)}>{plain(o.unit.name)}</button><button class="shrink-0 text-[13px] text-accent hover:underline" onclick={() => A.list(o.line)}>{o.line.n ? count(o.line.n, 'pair') : 'before a change'}</button></li>{/each}</ul>
      {:else}<p class="mt-1 text-[13px] text-mut">{s.none} That doesn't prove that there is none.</p>{/if}
    </section>
  {/each}
</div>

{#if A.parts.length > 1}<section class="mt-9"><h2 class="mb-4 text-[19px] leading-tight font-semibold tracking-tight">Inside</h2><AtlasMap /></section>{/if}
<section class="mt-9"><h2 class="mb-2 text-[19px] leading-tight font-semibold tracking-tight">Functions</h2><AtlasList fns={u.fns} /></section>
