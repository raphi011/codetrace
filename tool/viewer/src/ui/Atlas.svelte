<script lang="ts">
  import { onMount } from 'svelte';
  import { Search, X } from '@lucide/svelte';
  import { atlas, count } from '../lib/atlas.svelte';
  import { nav } from '../lib/history.svelte';
  import { licences } from '../lib/licences.svelte';
  import { plain } from '../lib/markdown';
  import { viewer } from '../lib/viewer.svelte';
  import AtlasEdge from './AtlasEdge.svelte';
  import AtlasFn from './AtlasFn.svelte';
  import AtlasHome from './AtlasHome.svelte';
  import AtlasList from './AtlasList.svelte';
  import AtlasPart from './AtlasPart.svelte';
  import ShelfButton from './ShelfButton.svelte';
  import Themes from './Themes.svelte';

  // The map of a project. The page is all of it or one part, and beside it is one function or the calls behind a line.
  const A = atlas!, D = A.D;
  let box: HTMLElement, side = $state<HTMLElement>(), input: HTMLInputElement;
  const listed = $derived(A.listed), open = $derived(A.fn >= 0 || !!listed), beside = $derived(open && viewer.w >= 1000), way = $derived(A.unit ? A.way(A.scope) : []);
  const found = $derived(A.find(A.text)), name = plain(D.module || D.title);
  const PANEL = 440, FEW = 12;
  // A new place begins at its top. Coming back, the keeper below puts it where it was.
  let shown = ''; $effect(() => { if (A.scope !== shown) { shown = A.scope; box.scrollTop = 0; } });
  let was = ''; $effect(() => { const at = A.fn + A.pair; if (at !== was) { was = at; if (side) side.scrollTop = 0; } });
  onMount(() => nav.keep('atlas', { save: () => box.scrollTop, restore: (y: number) => { shown = A.scope; box.scrollTop = y; } }));
  function key(e: KeyboardEvent) {
    if (e.defaultPrevented || e.altKey) return; const typing = /INPUT|SELECT|TEXTAREA/.test((e.target as HTMLElement).tagName);
    if ((e.key === 'k' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !typing && !e.metaKey && !e.ctrlKey)) { e.preventDefault(); input.select(); }
    else if (e.key === 'Escape' && !(e.target as HTMLElement).closest('[role=menu],[role=dialog]')) { if (A.text) { A.text = ''; input.blur(); } else if (open) A.close(); }
    else if (e.key === 'Enter' && e.target === input && A.text.trim() && !e.isComposing) { const u = found.units[0]; if (found.fns.length && !(u && u.short.toLowerCase() === A.text.trim().toLowerCase())) A.show(found.fns[0]); else if (u) A.go(u.id); }
  }
</script>

<svelte:window onkeydown={key} />

<header class="flex h-12 shrink-0 items-center gap-2 border-b bg-bg px-3 sm:gap-3 sm:px-4">
  <nav class="flex min-w-0 flex-1 items-center gap-1 overflow-hidden text-[15px]" aria-label="Where">
    <button class="max-w-64 truncate rounded px-1 font-semibold -outline-offset-2 hover:bg-raised {viewer.small ? 'min-w-10' : 'shrink-0'}" onclick={() => A.go('')} title="All of {name}">{viewer.small ? name.split('/').pop() : name}</button>
    {#each way as u, k (u.id)}<span class="text-mut" aria-hidden="true">›</span><button class="min-w-0 truncate rounded px-1 font-mono text-[13px] -outline-offset-2 hover:bg-raised {k === way.length - 1 ? 'font-medium' : 'text-mut max-sm:hidden'}" title={plain(u.name)} aria-current={k === way.length - 1 ? 'page' : undefined} onclick={() => A.go(u.id)}>{plain(u.short)}</button>{/each}
  </nav>
  <label class="flex h-8 w-64 min-w-24 shrink items-center max-sm:w-52 gap-2 rounded-md border bg-surface px-2.5 text-[13px] focus-within:border-accent"><Search size={14} class="shrink-0 text-mut" aria-hidden="true" /><input bind:this={input} bind:value={A.text} type="text" placeholder="Find package or function" aria-label="Find a package or a function" class="min-w-0 flex-1 bg-transparent outline-none placeholder:text-mut" />{#if A.text}<button aria-label="Clear" onclick={() => (A.text = '')}><X size={13} class="text-mut" /></button>{/if}</label>
  <ShelfButton /><span class="max-sm:hidden"><Themes /></span>
</header>
<div class="relative flex min-h-0 flex-1">
  <main bind:this={box} class="min-w-0 flex-1 overflow-y-auto">
    <div class="mx-auto max-w-[1080px] px-4 pt-7 pb-24 sm:px-8">
      {#if A.text.trim()}
        <h1 class="text-xl font-semibold">Found</h1>
        {#if found.units.length}<ul class="mt-3 flex flex-wrap gap-1.5">{#each found.units.slice(0, FEW) as u (u.id)}<li><button class="rounded-md border bg-surface px-2.5 py-1 font-mono text-[13px] wrap-anywhere hover:border-accent" onclick={() => A.go(u.id)}>{plain(u.name)}<span class="ml-2 font-sans text-xs text-mut">{u.kind === 'folder' ? count(u.pkgs, 'package') : count(u.fns.length, 'function')}</span></button></li>{/each}{#if found.units.length > FEW}<li class="py-1 text-[13px] text-mut">… {found.units.length - FEW} more</li>{/if}</ul>{/if}
        <div class="mt-4"><AtlasList fns={found.fns} found /></div>
      {:else if A.unit}{#key A.scope}<AtlasPart unit={A.unit} />{/key}
      {:else}<AtlasHome />{/if}
      <p class="mt-14 border-t pt-4 text-xs leading-relaxed text-mut">Made from the code as it was when this page was {D.date ? `written, and tests that ran until ${D.date}` : 'written'}. It has source and names of {plain(D.root)}, so pass it on only as you would the code. <button class="underline hover:text-ink" onclick={() => licences.show()}>Licences</button></p>
    </div>
  </main>
  {#if open}
    <aside bind:this={side} aria-label="Details" class="overflow-y-auto bg-bg px-4 pt-3 pb-10 {beside ? 'shrink-0 border-l' : 'absolute inset-x-0 bottom-0 z-20 h-3/4 border-t shadow-pop'}" style:width={beside ? PANEL + 'px' : undefined}>
      <button class="sticky top-0 z-10 float-right grid size-8 place-items-center rounded-md bg-bg text-mut hover:bg-raised hover:text-ink" title="Close (Esc)" aria-label="Close" onclick={() => A.close()}><X size={16} /></button>
      {#if A.fn >= 0}<AtlasFn i={A.fn} />
      {:else if listed}
        <h2 class="text-[15px] leading-snug font-semibold"><span class="font-mono wrap-anywhere">{plain(listed.from.short)}</span> calls <span class="font-mono wrap-anywhere">{plain(listed.to.short)}</span></h2>
        <p class="mt-1 text-[13px] leading-relaxed text-mut">{count(listed.edges.length, 'pair')} of functions, each with the calls in recordings that show it.</p>
        <ul class="mt-3">{#each listed.edges.slice(0, 200) as e}<li class="border-t py-2"><AtlasEdge {e} show="both" /></li>{/each}</ul>{#if listed.edges.length > 200}<p class="text-[13px] text-mut">… {listed.edges.length - 200} more. Narrow to one of the two to see them.</p>{/if}
      {/if}
    </aside>
  {/if}
</div>
