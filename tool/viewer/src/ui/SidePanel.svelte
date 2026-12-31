<script lang="ts">
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import X from '@lucide/svelte/icons/x';
  import { onMount } from 'svelte';
  import { alike, times } from '../lib/calls';
  import { fn } from '../lib/context';
  import { enlarge } from '../lib/enlarge.svelte';
  import { nav } from '../lib/history.svelte';
  import { objectTitle } from '../lib/objects';
  import { at } from '../lib/origins';
  import { diff, dull, isError, tidy } from '../lib/values';
  import { viewer } from '../lib/viewer.svelte';
  import { failedAt } from '../lib/words';
  import Add from './Add.svelte';
  import Bits from './Bits.svelte';
  import CallList from './CallList.svelte';
  import Enlarge from './Enlarge.svelte';
  import Foreign from './Foreign.svelte';
  import ObjectHistory from './ObjectHistory.svelte';
  import ObjectsHere from './ObjectsHere.svelte';
  import Origin from './Origin.svelte';
  import OpenIn from './OpenIn.svelte';
  import Source from './Source.svelte';
  import Value from './Value.svelte';

  // What the reader opened. With nothing open it follows the current call.
  const M = $derived(viewer.M!), p = $derived(viewer.panel), a = $derived(viewer.act);
  const title = $derived(!p ? M.label(a) : 'calls' in p ? M.label(viewer.about) : 'hiding' in p ? 'Hide functions' : 'objects' in p ? objectTitle(M, p.object) : 'file' in p ? `${p.file.split('/').pop()}:${p.line}` : p.name);

  const now = $derived.by(() => {
    if (p) return null;
    const n = M.T.nodes[a], f = M.fn(a), given = n.in.map((v, j): [string, string, string] => [f.params[j], v, at.given(a, j)]).filter((x) => !dull(tidy(x[1])));
    const recv = f.recv ? given.filter((x) => x[0] === f.params[0]) : [];
    return { n, recv, args: given.filter((x) => !recv.includes(x)), changed: n.in.flatMap((v, j) => (n.post[j] === undefined ? [] : diff(tidy(v), tidy(n.post[j]), f.params[j]))) };
  });
  const calls = $derived.by(() => {
    if (!p || !('file' in p)) return [];
    const fi = M.T.fns.findIndex((f) => f.file === p.file && f.line === p.line); return fi < 0 ? [] : M.order.filter((i) => M.T.nodes[i].fn === fi);
  });
  let listing = $state(false);

  // A named result has its name, others say what they are when there is more than one.
  const result = (j: number) => { const n = M.T.nodes[a], name = M.fn(a).results[j]; return name && name !== '_' ? name : n.out.length < 2 ? '' : j === n.out.length - 1 && isError(n.out[j]) ? 'Error' : `Result ${j + 1}`; };

  // What was opened takes the focus. Following the current call never does.
  let heading: HTMLElement | undefined = $state();
  $effect(() => { if (p) heading?.focus({ preventScroll: true }); });
  let box: HTMLElement | undefined = $state();
  $effect(() => { if (!p) void a; if (box) box.scrollTop = 0; });
  onMount(() => nav.keep('panel', { save: () => box?.scrollTop, restore: (y: number) => { if (box) box.scrollTop = y; } }));
  const button = 'h-8 rounded-md border px-3 text-[13px] font-medium hover:bg-surface';
</script>

{#snippet group(title: string, items: [string, string, string?][], id: string, bad = false)}
  <section class="border-b px-4 py-3.5 last:border-0">
    <h3 class="text-[13px] font-semibold {bad ? 'text-bad' : 'text-mut'}">{title}</h3>
    {#each items as [n, v, at], j (id + a + ':' + j)}<div class="mt-2"><Value name={n} value={v} {at} id="{id}{j}" /></div>{/each}
  </section>
{/snippet}

<aside aria-label={title} class="flex h-full flex-col bg-bg" {@attach enlarge.pane({ name: 'Panel', shows: () => (viewer.panel ? ['panel'] : ['panel', 'at']) })}>
  <header class="flex h-11 shrink-0 items-center gap-1 border-b pr-1.5 pl-4">
    {#if viewer.panels.length > 1}<button class="-ml-2 grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink" title="Back" aria-label="Back" onclick={() => viewer.panelBack()}><ArrowLeft size={16} aria-hidden="true" /></button>{/if}
    <h2 bind:this={heading} tabindex="-1" class="min-w-0 outline-none flex-1 truncate text-sm font-semibold {p && ('hiding' in p || 'text' in p || ('objects' in p && !p.object)) ? '' : 'font-mono text-[13px]'}" title={p && 'file' in p ? `${p.file}:${p.line}` : title}>{#if p}{title}{:else}<button class="max-w-full truncate align-bottom decoration-1 underline-offset-3 -outline-offset-2 hover:underline" title="Show the function in its file" onclick={() => viewer.code(a)}>{title}</button>{/if}</h2>
    {#if p && 'file' in p && M.T.fns.some((f) => f.file === p.file && f.line === p.line)}<Add what={() => fn(p.file, p.line)} name="this function" class="size-8!" />{/if}
    <Enlarge />
    <!-- The tab collapses it. What has none needs a button. -->
    {#if !viewer.tab}<button class="grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink" title="Close (Escape)" aria-label="Close" onclick={() => viewer.panelClose()}><X size={16} aria-hidden="true" /></button>{/if}
  </header>

  {#if p && 'file' in p}
    {#if viewer.review?.foreign(p.file, M)}<p class="shrink-0 border-b px-4 py-2"><Foreign file={p.file} /></p>{/if}
    {#if p.sig}<p class="max-h-28 shrink-0 overflow-y-auto border-b px-4 py-2.5 font-mono text-[13px] leading-normal wrap-anywhere">{p.sig}</p>{/if}
    {#if calls.length}
      <div class="shrink-0 border-b p-1.5">
        <button class="flex w-full items-center gap-1.5 rounded-md px-2 py-1 text-[13px] text-mut hover:bg-surface hover:text-ink pointer-coarse:py-2" aria-expanded={listing} onclick={() => (listing = !listing)}>
          <ChevronRight size={14} class="shrink-0 transition-transform duration-150 motion-reduce:transition-none {listing ? 'rotate-90' : ''}" aria-hidden="true" />{times(M, calls)}
        </button>
        {#if listing}
          <div class="max-h-48 overflow-y-auto pb-0.5"><CallList {calls} /></div>
        {/if}
      </div>
    {/if}
    <div class="min-h-0 flex-1"><Source file={p.file} line={p.line} /></div>
    <footer class="flex shrink-0 items-center gap-2 border-t py-1.5 pr-2 pl-4">
      <span class="min-w-0 flex-1 truncate font-mono text-xs text-mut" title={p.file}>{p.file}</span><OpenIn file={p.file} line={p.line} of={p} />
    </footer>
  {:else}
    <div bind:this={box} class="min-h-0 flex-1 overflow-y-auto">
      {#if now}
        {const n = $derived(now.n)}
        {#if n.panic}{@render group(failedAt(M, a), n.threw ? [['', n.threw]] : [], 'out', true)}{:else}{@render group(n.out.length ? 'Returned' : 'Returned nothing', n.out.map((v, j) => [result(j), v, at.gave(a, j)]), 'out', M.failed(a))}{/if}
        {@render group(now.args.length ? 'Given' : 'Given nothing that was recorded', now.args, 'in')}
        {#if now.changed.length}
          <section class="border-b px-4 py-3.5 last:border-0">
            <h3 class="text-[13px] font-semibold text-mut">Changed by the call</h3>
            {#each now.changed as x}
              <div class="mt-2 font-mono text-[13px] leading-[1.6] wrap-anywhere"><div class="font-semibold">{x.k}</div><del class="text-mut decoration-mut">{x.a}</del> <span class="text-mut" aria-hidden="true">→</span> <ins class="no-underline"><Bits text={x.b} /></ins></div>
            {/each}
          </section>
        {/if}
        {#if now.recv.length}{@render group('Called on', now.recv, 'on')}{/if}
        <ObjectsHere call={a} />
      {:else if p && 'hiding' in p}
        <div class="border-b px-4 py-3.5">
          <p class="leading-normal text-mut">A hidden call leaves a small link on its line. Calls that failed or have a note stay, unless you hide the function yourself. Press h to hide the current one.</p>
          <div class="mt-3 flex flex-wrap gap-2">
            <button class={button} onclick={() => viewer.toggleReveal()}>{viewer.reveal ? 'Hide them again' : 'Show all for now'}</button>
            {#if Object.keys(viewer.hid).length}<button class={button} onclick={() => viewer.resetHidden()}>Undo my changes</button>{/if}
          </div>
        </div>
        <div class="p-2">
          {#each viewer.names as e (e.name)}
            <button aria-pressed={e.off} class="group flex w-full items-baseline gap-3 rounded-md px-2 py-1.5 hover:bg-surface" onclick={() => viewer.hideFn(e.name, !e.off)}>
              <span class="min-w-0 flex-1 font-mono text-[13px] wrap-anywhere {e.off ? 'text-mut' : ''}">{e.name}</span>
              <span class="shrink-0 font-mono text-xs text-mut tabular-nums">{e.n}×</span>
              <span class="w-9 shrink-0 text-right text-[13px] font-medium {e.off ? 'text-accent' : 'text-mut group-hover:text-ink'}">{e.off ? 'Show' : 'Hide'}</span>
            </button>
          {/each}
        </div>
      {:else if p && 'calls' in p}
        {const all = $derived(alike(M, viewer.about))}
        <p class="border-b px-4 py-3 text-[13px] text-mut">{times(M, all)}</p>
        {#key M.T.nodes[viewer.about].fn}<div class="p-2"><CallList calls={all} at={viewer.about} /></div>{/key}
      {:else if p && 'objects' in p}
        <ObjectHistory id={p.object} />
      {:else if p && 'sig' in p}
        <p class="border-b px-4 py-3 font-mono text-[13px] leading-normal wrap-anywhere">{p.sig}</p>
        <p class="px-4 py-3.5 leading-relaxed">This lives outside your module, so it isn't in the trace.{#if p.url.startsWith('https://')}<br><a class="inline-flex items-center gap-1.5 font-medium text-accent hover:underline" href={p.url} target="_blank" rel="noopener noreferrer">Read the docs on {new URL(p.url).host.replace(/^www\./, '')}<ExternalLink size={13} aria-hidden="true" /></a>{/if}</p>
      {:else if p && 'value' in p}
        {#key p}<div class="px-4 py-3.5"><Value value={p.value} label={p.name} call={p.call} id="full" raw /></div>{#if p.at && p.call !== undefined}<Origin at={p.at} name={p.name} call={p.call} />{/if}{/key}
      {:else if p && 'text' in p}
        <pre class="px-4 py-3.5 font-mono text-[13px] leading-relaxed whitespace-pre-wrap wrap-anywhere">{p.text}</pre>
      {/if}
    </div>
  {/if}
</aside>
