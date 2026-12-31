<script lang="ts">
  import { onMount } from 'svelte';
  import { Search } from '@lucide/svelte';
  import { count, matching, page, type Listed } from '../lib/behaviour';
  import { nav } from '../lib/history.svelte';

  // All functions of a project, to pick one.
  let { all }: { all: Listed[] } = $props();
  const STEP = 200;
  let text = $state(''), most = $state(STEP), input = $state<HTMLInputElement>();
  const found = $derived(matching(all, text)), shown = $derived(found.slice(0, most));
  const known = (f: Listed) => [
    f.calls ? count(f.calls, 'recorded call') : f.old ? 'only calls of older code' : f.counted ? 'calls that were only counted' : 'no recording',
    f.state === 'reached' ? (f.tests ? count(f.tests, 'test') : '') : { start: 'only before or after the tests', unreached: 'no test reaches it', unknown: 'tests unknown' }[f.state as string] ?? '',
  ].filter(Boolean).join(', ');
  onMount(() => { const stop = nav.keep('functions', { save: () => text, restore: (t: string) => { text = t; } }); input?.focus({ preventScroll: true }); return stop; });
</script>

<svelte:window onkeydown={(e) => { if (e.key === '/' && e.target !== input && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); input?.select(); } }} />

<label class="mt-6 flex h-10 items-center gap-2.5 rounded-lg border bg-surface px-3 focus-within:border-accent"><Search size={16} class="shrink-0 text-mut" aria-hidden="true" /><input bind:this={input} bind:value={text} type="text" placeholder="Filter by name or file" aria-label="Filter the functions" class="min-w-0 flex-1 bg-transparent text-[15px] outline-none placeholder:text-mut" /></label>
<p class="sr-only" aria-live="polite">{found.length} of {all.length} shown</p>
<ul class="mt-4 border-t">
  {#each shown as f (f.key)}
    <li class="border-b"><a href={page(f.key)} class="block rounded-md px-3 py-2.5 -outline-offset-2 hover:bg-surface"><span class="block font-mono text-[14px] font-medium wrap-anywhere">{f.name}</span><span class="block text-[13px] leading-relaxed text-mut wrap-anywhere"><span class="font-mono text-xs">{f.file}:{f.line}</span>, {known(f)}</span></a></li>
  {:else}<li class="border-b px-3 py-10 text-center text-mut">{all.length ? `No function has “${text.trim()}”.` : 'The index has no functions yet.'}</li>{/each}
</ul>
{#if found.length > most}<button class="mt-2 rounded-md px-3 py-1.5 text-[13px] text-accent hover:bg-surface" onclick={() => (most += STEP)}>{found.length - most} more</button>{/if}
