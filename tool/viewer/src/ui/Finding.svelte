<script lang="ts">
  import { ArrowRight, TriangleAlert } from '@lucide/svelte';
  import { nav } from '../lib/history.svelte';
  import { chat } from '../lib/chat.svelte';
  import { enlarge } from '../lib/enlarge.svelte';
  import * as from from '../lib/context';
  import { viewer } from '../lib/viewer.svelte';
  import { cautions, held, kindOf, line, test } from '../lib/review.svelte';
  import type { Change, Evidence } from '../lib/types';
  import Add from './Add.svelte';
  import Enlarge from './Enlarge.svelte';
  import Parts from './Parts.svelte';
  import Toks from './Toks.svelte';

  // A finding's first page: what the reviewer says on one side, what was measured on the other.
  const desk = $derived(viewer.review!), f = $derived(desk.finding!), p = $derived(f.proof), fixed = $derived(!!p.after?.length);
  const words = (text: string) => viewer.parts({ text, evidence: f.evidence }), warn = $derived(cautions(f));
  const ink = $derived(f.severity === 'high' ? 'text-bad' : f.severity === 'medium' ? 'text-warn' : 'text-mut');
  const jump = (e: Evidence, run: '' | 'after') => nav.visit(() => { desk.enter(run); void viewer.go(e.call, /^return|^after |^threw/.test(e.name || '') || e.check === 'returned' ? 'ret' : e.line); });
  const files = $derived([...p.changes.filter((c) => c.fix), ...p.changes.filter((c) => !c.fix)]);
  // The lines of a change with the colours of the run that has them.
  const lines = (c: Change) => {
    let last = 0;
    return (c.lines || []).map((l) => {
      const M = desk.model(c.fix && l.op !== '-' ? 'after' : ''), gap = l.op !== '-' && last > 0 && l.n > last + 1; if (l.op !== '-') last = l.n;
      return { ...l, M, gap, toks: M.T.files[c.file] === undefined ? [{ t: l.t, c: '' }] : M.code(c.file)[l.n - 1] || [{ t: l.t, c: '' }] };
    });
  };
  let heading: HTMLElement | undefined = $state();
  $effect(() => { void f; heading?.focus({ preventScroll: true }); });
  const label = 'text-[13px] font-semibold text-mut', card = 'rounded-lg border bg-bg';
</script>

{#snippet said()}
  <div class="flex items-center gap-2"><p class="min-w-0 flex-1 text-[13px] font-semibold {ink}">{kindOf(f)}</p><Add what={() => from.finding(f)} name="this finding" /><Enlarge /></div>
  <h2 bind:this={heading} tabindex="-1" class="mt-1.5 text-[28px] leading-[1.15] font-semibold tracking-[-0.015em] text-balance outline-none max-[900px]:text-2xl">{f.title}</h2>
  <h3 class="mt-6 {label}">The reviewer says</h3>
  <p class="mt-1 text-[17px] leading-[1.65] text-pretty whitespace-pre-line max-[900px]:text-base"><Parts parts={words(f.claim)} /></p>
  {#if f.impact}<h3 class="mt-5 {label}">Why it matters, in their opinion</h3><p class="mt-1 text-[15px] leading-[1.6] text-pretty"><Parts parts={words(f.impact)} /></p>{/if}
{/snippet}

{#snippet steps()}
  <nav aria-label="Steps of the story" class="mt-8 -mx-2.5 border-t pt-4">
    {#each f.story as s, j}<button class="flex w-full items-baseline gap-3 rounded-md px-2.5 py-1.5 text-sm hover:bg-surface" onclick={() => desk.go({ view: 'story', step: j })}><span class="w-5 shrink-0 text-right text-mut tabular-nums">{j + 1}</span><span>{s.title}</span></button>{/each}
  </nav>
{/snippet}

{#snippet next()}
  <div class="flex shrink-0 justify-end border-t bg-bg py-2 pr-4 pl-8 max-[900px]:px-2"><button class="flex h-8 shrink-0 items-center gap-2 rounded-md px-3 text-[13px] font-medium pointer-coarse:h-10 bg-accent text-accent-ink hover:brightness-110" title="{f.story[0].title} (right arrow)" onclick={() => desk.go({ view: 'story', step: 0 })}>See how it happens<ArrowRight size={16} class="shrink-0" aria-hidden="true" /></button></div>
{/snippet}

{#snippet value(name: string, v: string, cls: string, e?: Evidence, run: '' | 'after' = '')}
  <div class="min-w-0 flex-1 basis-40 px-4 py-3">
    <dt class={label}>{name}</dt><dd class="mt-0.5 font-mono text-[17px] font-semibold wrap-anywhere {cls}">{v}</dd>
    {#if e}<dd class="mt-1"><button class="text-[13px] text-accent hover:underline" onclick={() => jump(e, run)}>Show in Read</button></dd>{/if}
  </div>
{/snippet}

{#snippet proof()}
  <section aria-label="Measured" class="{card} in-data-enlarged:rounded-none" {@attach enlarge.pane({ name: 'Measured' })}>
    <header class="border-b px-4 py-3"><div class="flex items-center gap-2"><h3 class="min-w-0 flex-1 font-semibold">{p.here ? 'Measured' : 'Measured, says the file,'} in {p.runs === 1 ? 'one run' : p.runs + ' runs'}</h3><Add what={() => from.measured(f)} name="what was measured" /><Enlarge /></div><p class="mt-1 font-mono text-[13px] leading-relaxed wrap-anywhere"><span class="text-mut">in {p.where}</span><br>{p.what}</p></header>
    <dl class="flex flex-wrap divide-x border-b">
      {@render value('The code as it is', p.got || '', 'text-bad', f.actual)}
      {@render value('Expected', p.want || '', '')}
      {#if p.now}{@render value('With the fix', p.now, '', f.fixed, 'after')}{/if}
    </dl>
    <ul class="space-y-1 px-4 py-3 text-[13px] leading-relaxed">
      <li>{held(p)}. The test {test(p.tests?.before)}{fixed ? `, with the fix it ${test(p.tests?.after)}` : '. No fix was run'}.</li>
      {#if p.why}<li>The test failed with: <q class="font-mono wrap-anywhere">{line(p.why)}</q></li>{/if}
      {#if p.said}<li>Expected by <span class="font-mono">{p.said.file}:{p.said.line}</span>: <q class="font-mono">{p.said.text.trim()}</q>{p.said.committed ? '' : " This line isn't committed."}</li>
      {:else}<li>What was expected is only the reviewer's judgement.</li>{/if}
      {#each p.same || [] as s}<li>The fix left this as it was: <span class="font-mono wrap-anywhere">{s}</span></li>{/each}
      {#if p.attempt > 1}<li>It was run {p.attempt} times until it was like this.</li>{/if}
    </ul>
    {#if warn.length}
      <ul class="space-y-1.5 border-t bg-warn/6 px-4 py-3 text-[13px] leading-relaxed">
        {#each warn as w}<li class="flex gap-2"><TriangleAlert size={14} class="mt-1 shrink-0 text-warn" aria-hidden="true" /><span class="min-w-0 wrap-anywhere">{w}</span></li>{/each}
      </ul>
    {/if}
  </section>
  {#each files as c (c.file + (c.fix ? '+' : ''))}
    <section aria-label="{c.fix ? 'Fix' : 'Proof'}, {c.file}" class="overflow-hidden {card}" {@attach enlarge.pane({ name: c.file })}><details open>
      <summary class="flex cursor-pointer flex-wrap items-center gap-x-3 gap-y-0.5 bg-surface px-4 py-2 in-data-enlarged:sticky in-data-enlarged:top-0 in-data-enlarged:z-10"><span class="font-mono text-[13px] font-semibold wrap-anywhere">{c.file}</span><span class="text-[13px] font-medium text-warn">{c.fix ? (c.new ? 'New file of the proposed fix' : 'Proposed fix') : 'Added for the proof'}, not in the repository</span><span class="ml-auto"></span><Add what={() => from.change(f, c)} name="this change" /><Enlarge /></summary>
      <div class="border-t py-2 font-mono text-[13px] leading-6">
        {#each lines(c) as l, k}
          {const run = $derived(from.runOf(l.M)), known = $derived(l.M.T.files[c.file] !== undefined)}
          {const mark = $derived(c.fix && !c.new ? l.op : '')}
          {#if l.gap}<div role="separator" aria-label="Lines left out" class="my-1.5 flex items-center gap-3 pl-6 text-mut"><span class="leading-none" aria-hidden="true">⋯</span><span class="h-px flex-1 bg-line"></span></div>{/if}
          <div data-file={known ? c.file : undefined} data-line={known ? l.n : undefined} data-run={known ? run : undefined} class="group/line relative flex {mark === '+' ? 'bg-accent/10' : mark === '-' ? 'bg-bad/10' : ''} {known && chat.marked(c.file, l.n, -1, l.M) ? 'bg-accent/25!' : ''}">
            <span data-no={known ? '' : undefined} title={known ? 'Select this line. Drag, or hold shift and click another number, for more' : undefined} class="w-11 shrink-0 pr-2 text-right text-xs leading-6 text-mut tabular-nums select-none {known ? 'cursor-pointer hover:text-ink' : ''}">{l.n}</span><span class="w-5 shrink-0 select-none {mark === '-' ? 'text-bad' : 'text-accent'}" aria-label={mark === '+' ? 'added' : mark === '-' ? 'removed' : undefined}>{mark}</span>
            <div class="min-w-0 flex-1 pr-3 whitespace-pre-wrap wrap-anywhere"><Toks toks={l.toks} M={l.M} /></div>
            {#if l.t.trim()}<Add what={() => from.change(f, c, k)} name="line {l.n}" class="absolute top-0 right-1 bg-bg opacity-0 group-hover/line:opacity-100 focus-visible:opacity-100 pointer-coarse:opacity-100" />{/if}
          </div>
        {/each}
      </div>
    </details></section>
  {/each}
  <section aria-label="How it was run" class="px-4 text-[13px] leading-relaxed text-mut">
    <p>{p.here ? '' : 'The file says: '}It ran in a copy of the code, recorded by {p.adapter}:</p><p class="mt-1 font-mono wrap-anywhere text-ink">{p.command}</p>
    {#if p.env}<p class="mt-1 font-mono text-xs wrap-anywhere">{Object.entries(p.env).map((e) => e.join('=')).join('  ')}</p>{/if}
  </section>
{/snippet}

{#if viewer.w >= 900}
  <main class="flex min-w-0 flex-1">
    <article class="flex w-[clamp(360px,38%,580px)] shrink-0 flex-col border-r" {@attach enlarge.pane({ name: 'The finding', inner: true })}>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div tabindex="0" role="region" aria-label="The finding" class="min-h-0 flex-1 overflow-y-auto px-8 pt-8 pb-8 -outline-offset-2 in-data-enlarged:px-[max(2rem,calc(50%-21rem))]">{@render said()}{@render steps()}</div>
      {@render next()}
    </article>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div tabindex="0" role="region" aria-label="The proof" class="min-w-0 flex-1 space-y-5 overflow-y-auto bg-surface/60 p-6 pb-24 -outline-offset-2" {@attach enlarge.pane({ name: 'The proof' })}>{@render proof()}</div>
  </main>
{:else}
  <main class="flex min-w-0 flex-1 flex-col" {@attach enlarge.pane({ name: 'The finding and its proof', inner: true })}>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div tabindex="0" role="region" aria-label="The finding and its proof" class="min-h-0 flex-1 overflow-y-auto -outline-offset-2"><article class="px-4 pt-5 pb-6">{@render said()}</article><div class="space-y-5 px-2 pb-4">{@render proof()}</div><div class="px-4 pb-8">{@render steps()}</div></div>
    {@render next()}
  </main>
{/if}
