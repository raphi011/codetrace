<script lang="ts">
  import { atlas, byTests, count, STATES, type State } from '../lib/atlas.svelte';
  import { plain } from '../lib/markdown';

  // The functions of a part, by file and line, or those that were found.
  let { fns, found = false }: { fns: number[]; found?: boolean } = $props();
  const A = atlas!, D = A.D, PAGE = 200;
  let only = $state<State | ''>(''), most = $state(PAGE), sort = $state<'place' | 'tests' | 'callers' | 'calls'>('place');
  $effect.pre(() => { void fns; most = PAGE; only = ''; });
  const n = $derived(A.states(fns)), shown = $derived.by(() => { const l = only ? fns.filter((f) => D.fns[f].state === only) : [...fns]; if (sort !== 'place') { const k = sort; l.sort((a, b) => D.fns[b][k] - D.fns[a][k]); } return l; });
  const grouped = $derived(sort === 'place' && !found);
  const chip = (on: boolean) => `h-7 rounded-md px-2.5 text-[13px] ${on ? 'bg-raised font-medium text-ink' : 'text-mut hover:bg-raised hover:text-ink'}`;
</script>

<div class="flex flex-wrap items-center gap-x-4 gap-y-1">
  <div class="flex flex-wrap" role="group" aria-label="Show">
    <button class={chip(!only)} aria-pressed={!only} onclick={() => (only = '')}>All {fns.length}</button>
    {#each STATES as s (s.id)}{#if n[s.id]}<button class="{chip(only === s.id)} flex items-center gap-1.5" aria-pressed={only === s.id} title={s.says} onclick={() => (only = only === s.id ? '' : s.id)}><span class="state-{s.id} size-2.5 rounded-full" aria-hidden="true"></span>{s.name} {n[s.id]}</button>{/if}{/each}
  </div>
  <label class="ml-auto flex items-center gap-1.5 text-[13px] text-mut">Order <select bind:value={sort} class="h-7 rounded-md border bg-bg px-1.5 text-ink"><option value="place">{found ? 'best match' : 'as in the files'}</option><option value="tests">most tests</option><option value="callers">most callers</option><option value="calls">most calls</option></select></label>
</div>
<ul class="mt-2 border-t">
  {#each shown.slice(0, most) as i, k (i)}
    {const f = $derived(D.fns[i])}
    {#if grouped && (k === 0 || D.fns[shown[k - 1]].file !== f.file)}<li class="border-b bg-surface px-2.5 py-1.5 font-mono text-xs text-mut wrap-anywhere">{plain(f.file)}</li>{/if}
    <li class="border-b"><button class="flex w-full items-center gap-2.5 px-2.5 py-1.5 -outline-offset-2 {A.fn === i ? 'bg-accent/12' : 'hover:bg-surface'}" onclick={() => A.show(i)}>
      <span class="state-{f.state} size-2.5 shrink-0 rounded-full" title={STATES.find((s) => s.id === f.state)!.name}></span>
      <span class="min-w-0 flex-1 font-mono text-[13px] leading-5 wrap-anywhere {f.lit ? 'pl-4 text-mut' : ''}">{plain(found ? f.name : f.own)}{#if !grouped}<span class="ml-2 text-xs text-mut">{plain(f.file)}:{f.line}</span>{/if}</span>
      <span class="shrink-0 text-right text-xs text-mut tabular-nums">{f.state === 'reached' ? byTests(f) : f.state === 'unreached' ? 'no test' : f.state === 'start' ? 'around tests' : f.state === 'apart' ? 'perhaps by a program' : 'unknown'}</span>
      <span class="w-18 shrink-0 text-right text-xs text-mut tabular-nums max-sm:hidden">{f.calls ? count(f.calls, 'call') : ''}</span>
    </button></li>
  {:else}<li class="border-b px-2.5 py-6 text-center text-mut">None</li>{/each}
</ul>
{#if shown.length > most}<button class="mt-2 h-8 rounded-md px-2.5 text-[13px] font-medium text-accent hover:bg-raised" onclick={() => (most += 1000)}>Show {Math.min(1000, shown.length - most)} more of {shown.length - most}</button>{/if}
