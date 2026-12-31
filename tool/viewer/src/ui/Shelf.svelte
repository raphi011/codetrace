<script lang="ts">
  import { onMount } from 'svelte';
  import { ChevronRight, Info, Map, Search, TriangleAlert } from '@lucide/svelte';
  import { licences } from '../lib/licences.svelte';
  import { nav } from '../lib/history.svelte';
  import { holds, kind, matching, shelf, type Card } from '../lib/shelf.svelte';
  import Command from './Command.svelte';
  import Themes from './Themes.svelte';

  // The start page of codetrace serve: what was recorded in a folder, the newest first.
  const list = shelf.list!, good = list.cards.filter((c) => !c.bad), bad = list.cards.filter((c) => c.bad);
  let text = $state(''), last = '', input = $state<HTMLInputElement>(), box: HTMLElement;
  // The paths and changes of a project stand there, unless it's looked for.
  const projects = list.projects ?? [], rows = good.filter((c) => !projects.some((p) => p.id === c.in));
  const shown = $derived(text.trim() ? matching(good, text) : rows), broken = $derived(matching(bad, text));
  /** Two with the same title are told apart by where they are, which is always there. */
  const facts = (c: Card) => [c.project, c.lang, holds(c)].filter(Boolean).join(' · ');
  /** All that the arrow keys go through, in the order of the page. The field is between the projects and the recordings. */
  const links = () => [...box.querySelectorAll<HTMLElement>('main li a')], below = (e: HTMLElement) => !!input && !!(input.compareDocumentPosition(e) & Node.DOCUMENT_POSITION_FOLLOWING);
  onMount(() => {
    const stop = nav.keep('shelf', { save: () => ({ text, last, y: box.scrollTop }), restore: (was: { text: string; last: string; y: number }) => { text = was.text; last = was.last; requestAnimationFrame(() => { box.scrollTop = was.y; links().find((e) => e.dataset.id === last)?.focus({ preventScroll: true }); }); } });
    input?.focus({ preventScroll: true }); return stop;
  });
  function key(e: KeyboardEvent) {
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return;
    const typing = e.target === input, all = links(), first = Math.max(0, all.findIndex(below)), on = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === '/' && !typing) { e.preventDefault(); input?.select(); return; }
    if (e.key === 'Escape' && text) { e.preventDefault(); text = ''; input?.focus(); return; }
    if (e.key === 'Enter' && typing && !e.isComposing) { e.preventDefault(); if (text.trim()) all.find(below)?.click(); return; }
    const d = e.key === 'ArrowDown' || (e.key === 'j' && !typing) ? 1 : e.key === 'ArrowUp' || (e.key === 'k' && !typing) ? -1 : 0; if (!d || !all.length) return;
    e.preventDefault(); const to = on < 0 ? (typing && d < 0 ? first - 1 : typing || !projects.length ? first : 0) : on + d;
    // The field is one of the stops on the way.
    if (to < 0 || (on >= 0 && input && below(all[on]) !== (all[to] ? below(all[to]) : true))) { input?.focus(); input?.scrollIntoView({ block: 'nearest' }); } else all[Math.min(all.length - 1, to)].focus();
  }
</script>

<svelte:window onkeydown={key} />

<div bind:this={box} class="min-h-0 flex-1 overflow-y-auto">
  <main class="mx-auto max-w-[860px] px-4 pt-8 pb-24 sm:px-8 sm:pt-12">
    <header class="flex items-start gap-4">
      <div class="min-w-0 flex-1">
        <h1 class="text-[28px] leading-tight font-semibold tracking-[-0.015em]">{projects.length ? (projects.length === 1 ? 'Project' : 'Projects') : 'Recordings'}</h1>
        <p class="mt-2 font-mono text-xs leading-relaxed text-mut wrap-anywhere">{#each list.places as p}<span class="block">{p}</span>{/each}</p>
      </div>
      <Themes />
    </header>
    {#if shelf.note}<p role="alert" class="mt-6 flex gap-2.5 rounded-lg border px-3.5 py-2.5 wrap-anywhere"><TriangleAlert size={16} class="mt-0.5 shrink-0 text-warn" aria-hidden="true" />{shelf.note}</p>{/if}

    {#if projects.length}
      <ul class="mt-8 grid gap-3" aria-label="Projects">
        {#each projects as p (p.id)}
          {const own = good.filter((c) => c.in === p.id)}
          <li class="rounded-lg border bg-surface">
            <a href="map-{p.id}/" class="group flex items-center gap-4 rounded-lg px-4 py-3.5 -outline-offset-2 hover:bg-raised/50">
              <Map size={18} class="shrink-0 text-accent" aria-hidden="true" />
              <span class="min-w-0 flex-1"><span class="block text-[17px] leading-snug font-semibold wrap-anywhere">{p.name}</span><span class="mt-0.5 block text-[13px] leading-relaxed text-mut wrap-anywhere">{p.recordings ? `Its map, where to start, and what each function did in ${p.recordings === 1 ? '1 recording' : p.recordings + ' recordings'}` : 'Its map. Nothing is recorded yet, and the map says how to begin'}</span>{#if projects.some((o) => o !== p && o.name === p.name)}<span class="block font-mono text-xs leading-relaxed text-mut wrap-anywhere">{p.dir}</span>{/if}</span>
              <ChevronRight size={18} class="shrink-0 text-mut group-hover:text-ink" aria-hidden="true" />
            </a>
            {#if own.length}<ul class="border-t px-4 py-2 pl-[3.125rem]">{#each own as c (c.id)}<li class="py-1 leading-snug wrap-anywhere"><a class="font-medium text-accent hover:underline" href={shelf.href(c)}>{c.title}</a> <span class="text-[13px] text-mut">{kind(c)}, {holds(c)}</span></li>{/each}</ul>{/if}
          </li>
        {/each}
      </ul>
      <h2 class="mt-12 text-[19px] leading-tight font-semibold tracking-tight">Recordings</h2>
    {/if}

    {#if rows.length || broken.length}
      <label class="{projects.length ? 'mt-4' : 'mt-8'} flex h-10 items-center gap-2.5 rounded-lg border bg-surface px-3 focus-within:border-accent"><Search size={16} class="shrink-0 text-mut" aria-hidden="true" /><input bind:this={input} bind:value={text} type="text" placeholder="Filter by title, project, branch or file" aria-label="Filter the recordings" class="min-w-0 flex-1 bg-transparent text-[15px] outline-none placeholder:text-mut" /></label>
      <p class="sr-only" aria-live="polite">{shown.length} of {good.length} shown</p>
      <ol class="mt-4 border-t">
        {#each shown as c (c.id)}
          <li class="border-b">
            <a href={shelf.href(c)} data-id={c.id} class="group flex items-center gap-4 rounded-md px-3 py-3.5 -outline-offset-2 hover:bg-surface focus-visible:bg-surface" onclick={() => (last = c.id)}>
              <span class="min-w-0 flex-1">
                <span class="flex flex-wrap items-baseline gap-x-3 text-[13px] text-mut"><span class="font-semibold {c.kind !== 'trace' ? 'text-warn' : c.steps ? 'text-accent' : ''}">{kind(c)}</span><time>{c.date}</time></span>
                <span class="mt-0.5 block text-[17px] leading-snug font-semibold text-pretty wrap-anywhere">{c.title}</span>
                <span class="mt-1 block text-[13px] leading-relaxed text-mut wrap-anywhere">{facts(c)}</span>
                <span class="block text-xs leading-relaxed text-mut wrap-anywhere"><span class="font-mono">{c.name}</span>{#if c.git}, <span title={c.git.subject}>at <span class="font-mono">{c.git.commit.slice(0, 7)}</span>{c.git.branch ? ' on ' + c.git.branch : ''}</span>{c.git.dirty ? ' with uncommitted changes' : ''}{/if}</span>
                {#if c.changed > 0}<span class="mt-1 flex items-center gap-1.5 text-[13px] text-mut"><TriangleAlert size={13} class="shrink-0 text-warn" aria-hidden="true" />{c.changed === 1 ? '1 file has' : c.changed + ' files have'} changed since</span>{/if}
                {#if c.closed}<span class="mt-1 flex gap-1.5 text-[13px] text-mut"><Info size={13} class="mt-1 shrink-0" aria-hidden="true" /><span class="min-w-0 wrap-anywhere">To read only, without chat and editors: {c.closed}</span></span>{/if}
              </span>
              <ChevronRight size={18} class="shrink-0 text-mut group-hover:text-ink" aria-hidden="true" />
            </a>
          </li>
        {:else}<li class="border-b px-3 py-10 text-center text-mut">{good.length ? `No recording has “${text.trim()}”.` : 'None of these can be opened.'}</li>{/each}
      </ol>
      {#if list.cut}<p class="mt-3 px-3 text-[13px] text-mut">There is more than was looked at. Reload to look further, or name the folder: <code class="font-mono text-ink">codetrace serve FOLDER</code></p>{/if}

      {#if broken.length}
        <section aria-labelledby="broken" class="mt-12">
          <h2 id="broken" class="text-[19px] leading-tight font-semibold tracking-tight">Can't be opened</h2>
          <ul class="mt-3">
            {#each broken as c (c.id)}
              <li class="border-t border-dashed px-3 py-3">
                <p class="text-[15px] font-medium wrap-anywhere">{c.title}</p>
                <p class="mt-0.5 text-[13px] leading-normal text-mut wrap-anywhere"><span class="font-mono text-xs">{c.name}</span>: {c.bad}. {c.kind === 'changes' ? 'Make it again:' : c.kind !== 'trace' ? 'How to go on:' : 'Record it again:'}</p>
                <div class="mt-1.5"><Command text={c.do} /></div>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
    {:else}
      <section class={projects.length ? 'mt-3' : 'mt-12 border-t pt-8'}>
        <h2 class="{projects.length ? 'text-[15px]' : 'text-[17px]'} font-semibold">{projects.length ? 'None besides those of the index' : 'Nothing was recorded here yet'}</h2>
        <p class="mt-2 max-w-[60ch] leading-relaxed text-mut">Record a test in your project, then reload this page:</p>
        <div class="mt-3 max-w-[60ch]"><Command text="codetrace record -run TestName" /></div>
        <p class="mt-4 max-w-[60ch] leading-relaxed text-mut">Recordings somewhere else show up when you name their folder: <code class="font-mono text-[13px] text-ink">codetrace serve FOLDER</code></p>
        {#if list.cut}<p class="mt-4 text-[13px] text-mut">Not all of this folder was looked at.</p>{/if}
      </section>
    {/if}
    {#if !projects.length}
      <section class="mt-10"><h2 class="text-[15px] font-semibold">To see a whole project</h2>
        <p class="mt-1 max-w-[60ch] leading-relaxed text-mut">An index gives it a map here: its packages, where to start, and what each function did. Run this in the project, then reload this page:</p>
        <div class="mt-3 max-w-[60ch]"><Command text="codetrace index && codetrace atlas -record 5 -no-open" /></div>
      </section>
    {/if}
    <button class="mt-12 text-xs text-mut hover:text-ink" onclick={() => licences.show()}>Licences</button>
  </main>
</div>
