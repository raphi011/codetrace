<script lang="ts">
  import { onMount } from 'svelte';
  import { TriangleAlert } from '@lucide/svelte';
  import { about, ORDER, RAN, STATES, tally, type When } from '../lib/changes.svelte';
  import { nav } from '../lib/history.svelte';
  import { licences } from '../lib/licences.svelte';
  import { shelf } from '../lib/shelf.svelte';
  import type { ChangedFn, ChangedLine, Differs, Side } from '../lib/types';
  import { viewer } from '../lib/viewer.svelte';
  import Where from './Where.svelte';

  // What a branch changes in behaviour: each changed function with what differed in the recordings, beside its diff.
  const walk = $derived(viewer.walk!), C = $derived(walk.C), states = $derived(tally(C)), wide = $derived(viewer.w >= 1100);
  const fns = $derived(C.fns!.map((f, i) => ({ f, i })).sort((a, b) => ORDER.indexOf(a.f.state) - ORDER.indexOf(b.f.state) || a.i - b.i));
  const BIG = 120, ink = (s: string) => (s === 'differs' ? 'text-accent' : s === 'unrun' || s === 'unknown' || s === 'unrecorded' ? 'text-warn' : 'text-mut');
  const c = $derived(C.count), parts = $derived(([['recorded', c.recorded], ['tested', c.tested], ['start', c.start], ['unrun', c.unrun], ['unknown', c.unknown]] as const).filter(([, n]) => n));
  const bar: Record<string, string> = { recorded: 'bg-accent', tested: 'bg-accent/40', start: 'bg-mut/40', unrun: 'bg-warn', unknown: 'bg-warn/40' }, told: Record<string, string> = { recorded: 'ran in a recorded test', tested: 'ran only in other tests', start: 'ran only before or after the tests', unrun: 'ran in no test', unknown: 'unknown' };
  const left = $derived(C.fns!.map((f) => ({ f, lines: (f.lines || []).filter((l) => l.ran === 'unrun' || l.ran === 'unknown') })).map((x) => ({ ...x, whys: [...new Set(x.lines.map((l) => l.why).filter(Boolean))] })).filter((x) => x.lines.length));
  const side = (s: Side) => (s.tree ? `, on ${s.commit.slice(0, 10)}` : ` at ${s.commit.slice(0, 10)}`) + (s.subject ? ` (${s.subject})` : '');
  let box: HTMLElement;
  onMount(() => { box.focus({ preventScroll: true }); return nav.keep('changes', { save: () => box.scrollTop, restore: (y: number) => { box.scrollTop = y; } }); });
  const to = (i: number) => { const e = document.getElementById('fn-' + i); e?.scrollIntoView({ block: 'start' }); e?.focus({ preventScroll: true }); };
  const h2 = 'text-[19px] leading-tight font-semibold tracking-tight', small = 'text-[13px] leading-relaxed', link = 'text-accent hover:underline';
</script>

{#snippet calls(d: Differs)}
  <span class="inline-flex gap-2.5 text-[13px] whitespace-nowrap">
    {#if C.tests!.length > 1}<span class="text-mut" title={C.tests![d.test].id}>Test {d.test + 1}</span>{/if}
    {#each [0, 1] as const as w}{#if d.call[w] >= 0 && C.runs[d.test]?.[w]}<button class={link} title="Open this call, {w ? 'after' : 'before'} the change, in {C.tests![d.test].id}" onclick={() => walk.open(d.test, w as When, d.call[w])}>{w ? 'After' : 'Before'} #{d.call[w]}</button>{/if}{/each}
  </span>
{/snippet}

{#snippet diffs(l: Differs[], more = 0)}
  <ul class="mt-2 divide-y">
    {#each l as d}
      <li class="py-2 {small}">
        <div class="flex flex-wrap items-baseline gap-x-3"><span class="min-w-0 flex-1 font-mono wrap-anywhere {d.state === 'differs' ? 'font-semibold' : 'text-mut'}">{about(d)}</span>{@render calls(d)}</div>
        {#if d.state !== 'varies'}<p class="font-mono wrap-anywhere"><span class="text-mut">{d.a}</span><span class="px-2 text-mut" aria-label="became">→</span><span>{d.b}</span></p>{/if}
        {#each d.so || [] as x}<p class="mt-1 pl-4 font-mono wrap-anywhere"><span class="mr-1.5 font-sans text-mut">So</span>{x.what}: <span class="text-mut">{x.a}</span><span class="px-2 text-mut" aria-label="became">→</span>{x.b}</p>{/each}
        {#if d.more}<p class="text-mut">The same in {d.more} more {d.more === 1 ? 'call' : 'calls'}</p>{/if}
      </li>
    {/each}
    {#if more}<li class="py-2 text-mut {small}">and {more} more</li>{/if}
  </ul>
{/snippet}

{#snippet code(file: string, lines: ChangedLine[])}
  <div class="overflow-hidden py-1.5 font-mono text-[13px] leading-6">
    {#each lines as l, k}
      {const ran = $derived(RAN[l.ran || ''])}
      {const p = $derived(lines[k - 1])}
      {#if p && l.op !== '-' && p.op !== '-' && l.n > p.n + 1}<div class="my-1 flex items-center gap-3 pl-3 text-mut"><span aria-hidden="true">⋯</span><span class="h-px flex-1 bg-line"></span></div>{/if}
      <div class="flex {l.op === '+' ? 'bg-accent/10' : l.op === '-' ? 'bg-bad/10' : ''}">
        <span class="w-14 shrink-0 pl-2 font-sans text-[11px] select-none {l.ran === 'unrun' || l.ran === 'unknown' ? 'font-semibold text-warn' : 'text-mut'}" title={ran ? ran[1] + (l.why ? ': ' + l.why : '') : undefined}>{ran?.[0] ?? ''}</span>
        <span class="w-9 shrink-0 pr-2 text-right text-xs leading-6 text-mut tabular-nums select-none">{l.n}</span><span class="w-4 shrink-0 select-none {l.op === '-' ? 'text-bad' : 'text-accent'}" aria-label={l.op === '+' ? 'added' : l.op === '-' ? 'removed' : undefined}>{l.op}</span>
        <div class="min-w-0 flex-1 pr-3 whitespace-pre-wrap wrap-anywhere">{#each walk.toks(file, l) as t}<span class={t.c}>{t.t.replace(/\t/g, '  ')}</span>{/each}</div>
      </div>
    {/each}
  </div>
{/snippet}

{#snippet folded(file: string, lines: ChangedLine[])}
  {#if lines.length > BIG}
    {let open = $state(false)}
    <details bind:open><summary class="cursor-pointer px-3 py-2 text-mut {small}">{lines.length} lines of the diff</summary>{#if open}{@render code(file, lines)}{/if}</details>
  {:else}{@render code(file, lines)}{/if}
{/snippet}

{#snippet place(f: ChangedFn)}<span class="font-mono text-xs text-mut wrap-anywhere">{f.file}:{f.line}{f.was ? `, was ${f.was}` : ''}{f.wasIn ? `, was in ${f.wasIn}` : ''}</span>{/snippet}

<div bind:this={box} tabindex="-1" class="min-h-0 flex-1 overflow-y-auto outline-none">
  <main class="mx-auto max-w-[1320px] px-4 pt-6 pb-24 sm:px-8 sm:pt-8">
    <Where tip="It and all that it leads to are about the code as it is now" />
    <header>
        <h1 class="text-[28px] leading-tight font-semibold tracking-[-0.015em] text-balance wrap-anywhere">{C.title}</h1>
        <dl class="mt-3 grid grid-cols-[auto_1fr] gap-x-3 {small}"><dt class="text-mut">Before</dt><dd class="wrap-anywhere">{C.base.name}<span class="text-mut">{side(C.base)}</span></dd><dt class="text-mut">After</dt><dd class="wrap-anywhere">{C.head.name}<span class="text-mut">{side(C.head)}</span></dd></dl>
        {#if shelf.map}<p class="mt-3 text-mut {small}">The map, and all that it leads to, is about the code as it is now, which can be neither of these two.</p>{/if}
    </header>
    {#if !C.here}<p role="note" class="mt-6 flex gap-2.5 rounded-lg border border-warn/60 bg-warn/6 px-4 py-3 text-[15px] leading-relaxed"><TriangleAlert size={16} class="mt-1 shrink-0 text-warn" aria-hidden="true" /><span class="min-w-0"><strong class="font-semibold">This wasn't made here.</strong> All of it is only what the file says, and it can be made up. <code class="font-mono text-[13px]">codetrace changes</code> makes it again.</span></p>{/if}
    {#if C.warn?.length}<div role="note" class="mt-6 flex gap-2.5 rounded-lg border border-warn/60 bg-warn/6 px-4 py-3 text-[15px] leading-relaxed"><TriangleAlert size={16} class="mt-1 shrink-0 text-warn" aria-hidden="true" /><div class="min-w-0 space-y-2">{#each C.warn as s}<p class="wrap-anywhere">{s}</p>{/each}</div></div>{/if}
    {#if C.summary}<p class="mt-6 max-w-[75ch] text-[17px] leading-[1.65] text-pretty whitespace-pre-line">{C.summary.text}</p>{/if}

    <section aria-label="Changed lines" class="mt-8">
      {#if c.all}
        <div class="flex h-2 gap-0.5 overflow-hidden rounded-full" aria-hidden="true">{#each parts as [k, n] (k)}<span class={bar[k]} style:flex-grow={n}></span>{/each}</div>
        <p class="mt-2 flex flex-wrap gap-x-5 gap-y-1 {small}"><span>{c.all} changed {c.all === 1 ? 'line' : 'lines'} of code in functions</span>{#each parts as [k, n] (k)}<span class="flex items-center gap-1.5 text-mut"><span class="size-2 rounded-full {bar[k]}" aria-hidden="true"></span>{n} {told[k]}</span>{/each}</p>
      {:else}<p class="text-mut">No line of code in a function changed.</p>{/if}
    </section>

    {#if fns.length}
      <nav aria-label="Changed functions" class="mt-8 gap-x-10 border-y py-4 sm:columns-2">
        {#each states as [s, n] (s)}
          <div class="mb-3 break-inside-avoid"><p class="font-semibold {small} {ink(s)}">{STATES[s]}: {n}</p>
            {#each fns.filter((x) => x.f.state === s) as { f, i } (i)}<button class="block max-w-full truncate py-0.5 text-left font-mono text-[13px] hover:underline" onclick={() => to(i)}>{f.name}</button>{/each}
          </div>
        {/each}
      </nav>
      <h2 class="mt-10 {h2}">Changed functions</h2>
      {#each fns as { f, i } (i)}
        <section id="fn-{i}" tabindex="-1" aria-label={f.name} class="mt-4 scroll-mt-4 overflow-hidden rounded-lg border outline-none focus:border-mut">
          <header class="flex flex-wrap items-baseline gap-x-4 gap-y-0.5 border-b bg-surface px-4 py-2.5"><h3 class="font-mono text-[15px] font-semibold wrap-anywhere">{f.name}</h3>{@render place(f)}<span class="ml-auto font-semibold {small} {ink(f.state)}">{STATES[f.state] ?? f.state}</span></header>
          <div class={wide && f.lines?.length ? 'grid grid-cols-2 divide-x' : 'divide-y'}>
            <div class="min-w-0 px-4 py-3">
              {#if f.note}<p class="mb-3 text-[15px] leading-relaxed text-pretty whitespace-pre-line">{f.note.text}</p>{/if}
              <p class="wrap-anywhere {small}">{f.says}</p>
              {#if f.how}<p class="mt-1 text-mut {small}">Taken for the same function: {f.how}</p>{/if}
              {#if f.open}<p class="mt-1 text-warn {small}">Not matched: {f.open}</p>{/if}
              {#if f.diffs?.length}{@render diffs(f.diffs, f.others)}{:else if f.first}<p class="mt-2 flex gap-2.5 {small}"><span class="text-mut">Such as</span>{@render calls(f.first)}</p>{/if}
              {#each f.more || [] as m}<p class="mt-2 flex gap-2 text-mut {small}"><TriangleAlert size={13} class="mt-1 shrink-0 text-warn" aria-hidden="true" /><span class="min-w-0 wrap-anywhere">{m}</span></p>{/each}
            </div>
            {#if f.lines?.length}<div class="min-w-0">{@render folded(f.file, f.lines)}</div>{/if}
          </div>
        </section>
      {/each}
    {/if}

    {#if left.length}
      <section class="mt-12"><h2 class={h2}>Changed lines that no test ran</h2>
        <ul class="mt-2">{#each left as { f, lines, whys }}<li class="flex flex-wrap gap-x-4 border-t py-2 {small}"><span class="font-mono font-semibold wrap-anywhere">{f.name}</span><span class="font-mono text-mut wrap-anywhere">{f.file}</span><span class="font-mono wrap-anywhere">{lines.slice(0, 20).map((l) => l.op + l.n + (l.ran === 'unknown' ? '?' : '')).join(' ')}{lines.length > 20 ? ` and ${lines.length - 20} more` : ''}</span>{#each whys as w}<span class="basis-full wrap-anywhere text-mut">{w}</span>{/each}</li>{/each}</ul>
        {#if left.some((x) => x.lines.some((l) => l.ran === 'unknown'))}<p class="mt-1 text-mut {small}">With a question mark nobody knows whether one did.</p>{/if}
      </section>
    {/if}

    {#if C.further!.length}
      <section class="mt-12"><h2 class={h2}>Not changed, but different</h2><p class="mt-1 text-mut {small}">The code of these is the same. What they get or use isn't.</p>
        {#each C.further! as f}<div class="mt-3 border-t pt-3"><h3 class="flex flex-wrap items-baseline gap-x-4"><span class="font-mono text-sm font-semibold wrap-anywhere">{f.name}</span>{@render place(f)}</h3>{#if f.note}<p class="mt-1 text-[15px] leading-relaxed">{f.note.text}</p>{/if}{@render diffs(f.diffs || [], f.others)}</div>{/each}
        {#if C.beyond}<p class="mt-3 text-mut {small}">and {C.beyond} more functions</p>{/if}
      </section>
    {/if}

    {#if C.outside!.length}
      <section class="mt-12"><h2 class={h2}>Changed code outside of functions</h2><p class="mt-1 text-mut {small}">Nothing counts whether it ran.</p>
        {#each C.outside! as o}<div class="mt-3 overflow-hidden rounded-lg border"><p class="border-b bg-surface px-4 py-2 wrap-anywhere {small}"><span class="font-mono font-semibold">{o.file}</span>{#if o.names?.length}<span class="text-mut">: {o.names.join(', ')}{o.used?.length ? `, named in ${o.used.join(', ')}` : ''}</span>{/if}</p>{@render folded(o.file, o.lines || [])}</div>{/each}
      </section>
    {/if}

    {#if C.renamed?.length}
      <section class="mt-12"><h2 class={h2}>Only moved or renamed</h2>
        {#each C.renamed as f}<div class="mt-2 border-t pt-2"><p class="flex flex-wrap items-baseline gap-x-4"><span class="font-mono text-sm font-semibold wrap-anywhere">{f.name}</span>{@render place(f)}</p>{#if f.how}<p class="text-mut {small}">{f.how}</p>{/if}{#if f.diffs?.length}{@render diffs(f.diffs, f.others)}{/if}</div>{/each}
      </section>
    {/if}

    {#if C.news!.length}
      <section class="mt-12"><h2 class={h2}>Tests that are new, gone or don't say the same</h2>
        <ul class="mt-2">{#each C.news! as t}<li class="border-t py-2 wrap-anywhere {small}"><span class="font-mono">{t.id}</span> {t.says}</li>{/each}</ul>
      </section>
    {/if}

    <section class="mt-12"><h2 class={h2}>Recorded tests</h2>
      {#each C.how! as h}<p class="mt-1 max-w-[90ch] text-mut {small}">{h}</p>{/each}
      <ol class="mt-3">
        {#each C.tests! as t, i}
          <li class="border-t py-3 {small}"><p class="font-mono font-semibold wrap-anywhere">{i + 1}. {t.id}</p><p class="text-mut">{t.why}</p>
            {#each [0, 1] as const as w}
              <p class="wrap-anywhere">{#if C.runs[i][w]}<button class={link} onclick={() => walk.open(i, w as When)}>{w ? 'After' : 'Before'}</button>: <span class={t.said[w] === 'passed' ? '' : 'text-bad'}>{t.said[w]}{t.failed[w] ? `: ${t.failed[w]}` : ''}</span><span class="text-mut">, {t.calls[w]} {t.calls[w] === 1 ? 'call' : 'calls'}, {t.checks[w]}</span>{:else}{w ? 'After' : 'Before'}: <span class="text-warn">no recording: {t.missing[w]}</span>{/if}</p>
            {/each}
            {#if t.changed}<p class="text-mut">{t.changed}</p>{/if}
            {#if t.laid?.length}<p class="text-mut wrap-anywhere">It is new, so before the change it ran with these files of the head: {t.laid.join(', ')}</p>{/if}
            {#if t.diffs?.length}<p class="mt-2">What the test itself calls:</p>{@render diffs(t.diffs)}{/if}
          </li>
        {/each}
      </ol>
    </section>

    {#if C.files!.length}
      <section class="mt-12"><h2 class={h2}>Changed files</h2>
        <ul class="mt-2">{#each C.files! as f}<li class="border-t py-1.5 wrap-anywhere {small}"><span class="font-mono">{f.file}</span><span class="text-mut">: {f.is}{f.was ? `, was ${f.was}` : ''}, {f.kind === 'test' ? 'tests or their data' : f.kind === 'source' ? 'code' : 'no code of the module'}{f.why ? `, ${f.why}` : ''}{f.tests?.length ? `, read by ${f.tests.join(', ')}` : ''}</span></li>{/each}</ul>
      </section>
    {/if}
    {#if C.notes!.length}<section class="mt-12"><h2 class={h2}>Notes</h2>{#each C.notes! as n}<p class="mt-1 wrap-anywhere {small}">{n}</p>{/each}</section>{/if}
    <button class="mt-12 text-xs text-mut hover:text-ink" onclick={() => licences.show()}>Licences</button>
  </main>
</div>
