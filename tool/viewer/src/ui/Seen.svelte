<script lang="ts">
  import { also, bad, behaviour, count, ended, place, ranges, short, told, wayEnds, within, type At, type Behaviour, type Line, type Observed, type Place, type Told, type Way } from '../lib/behaviour';
  import { tokenize } from '../lib/tokens';
  import type { Trace } from '../lib/types';
  import { viewer } from '../lib/viewer.svelte';
  import Bits from './Bits.svelte';

  // The calls of one version of a function, by the way that they went through it, beside its code.
  let { b, o, old = false }: { b: Behaviour; o: Observed | null; old?: boolean } = $props();
  const STEP = 6, FEW = 2;
  let picked = $state(-1), most = $state(STEP), open = $state<Record<number, boolean>>({});
  /** Beside the ways if there is room. If not, the code stands below the way that was picked, so that one sees at once what it ran. */
  const wide = $derived(viewer.w >= 1024);
  const way = $derived<Way | undefined>(o?.ways[picked]);
  const lines = $derived<Line[]>(o?.source ? o.source.map((text, i) => ({ n: o.from + i, text, is: 'seen' })) : b.code);
  /** By its looks only: the page has no more of the code than this. */
  const toks = $derived(tokenize({ files: { [b.file]: lines.map((l) => l.text).join('\n') }, refs: {}, defs: [], fns: [], lang: behaviour!.lang } as unknown as Trace, b.file));
  const base = $derived(Math.min(...lines.filter((l) => l.text.trim()).map((l) => /^\s*/.exec(l.text)![0].replace(/\t/g, '  ').length)));
  const indent = (l: Line) => /^\s*/.exec(l.text)![0].replace(/\t/g, '  ').length - base;
  // Without a way that was picked, the code says what is known of it. An older version has only its calls.
  const NOTE: Record<string, [string, string]> = { unreached: ['never ran', 'text-warn'], unknown: ['unknown', 'border-dashed text-mut'], reached: ['not seen', 'text-mut'], start: ['outside tests', 'text-mut'] };
  function mark(i: number): { key: string; word: string; tone: string; dim: boolean } {
    const l = lines[i];
    if (way) {
      const at = (key: string, word: string, tone = 'text-mut', dim = true) => ({ key, word, tone, dim });
      return within(way.skipped, l.n) ? at('no', 'didn’t run') : within(way.unsure, l.n) ? at('unsure', 'unknown', 'text-warn') : within(way.inner, l.n) ? at('inner', 'inner function') : within(way.only, l.n) ? at('only', o!.ways.length > 1 ? 'not all ways' : '', 'text-accent', false) : at('ran', '', '', false);
    }
    const n = !old && (l.is !== 'reached' || b.now) ? NOTE[l.is] : undefined; return { key: n ? l.is : '', word: n?.[0] ?? '', tone: n?.[1] ?? '', dim: false };
  }
  const marks = $derived(lines.map((l, i) => ({ ...mark(i), blank: !l.text.trim() || (!way && l.is === 'no code') })));
  /** The word stands where such lines begin. */
  const begins = (i: number) => { let k = i - 1; while (k >= 0 && marks[k].blank) k--; return !marks[i].blank && !!marks[i].word && (k < 0 || marks[k].key !== marks[i].key); };
  const span = (l: Place[]) => (l.length === 1 && l[0].from === l[0].to ? 'line ' : 'lines ') + ranges(l);
  const link = (a: At) => place(b, a);
  const more = 'rounded-md px-2 py-1 text-[13px] text-accent hover:bg-surface pointer-coarse:py-2';
</script>

{#snippet call(t: Told, big: boolean)}
  {const to = $derived(link(t.s.at))}
  <svelte:element this={to ? 'a' : 'div'} href={to} title={t.full.length > 1500 ? t.full.slice(0, 1500) + '…' : t.full} class="block rounded-md px-2.5 py-1.5 font-mono text-[13px] leading-[1.55] wrap-anywhere {big ? 'bg-surface' : ''} {to ? 'hover:bg-raised' : ''}">
    <span class="block">{#if t.given.length}{#each t.given as x, i}{i ? ', ' : ''}<span class="text-mut">{x.name} =</span>{' '}<Bits text={x.value} />{/each}{:else}<span class="font-sans text-mut italic">{t.s.given.length ? 'arguments that say nothing' : 'no arguments'}</span>{/if}</span>
    <span class="flex gap-2"><span class="shrink-0 {bad(t.s.end) ? 'text-bad' : 'text-mut'}" aria-label={bad(t.s.end) ? 'failed with' : 'gave'}>→</span><span class="min-w-0 flex-1">{#if t.gave}<Bits text={t.gave} />{:else}<span class="font-sans text-mut italic">{t.empty}</span>{/if}</span><span class="shrink-0 self-end font-sans text-xs text-mut tabular-nums">{t.s.calls > 1 ? count(t.s.calls, 'call') : ''}{#if to}<span class="ml-1.5 text-accent">{t.s.calls > 1 ? 'See the first' : 'See it'}</span>{/if}</span></span>
  </svelte:element>
{/snippet}

{#snippet code()}
  <section aria-label="Code" class="min-w-0 {!o ? '' : wide ? 'sticky top-4 order-2' : picked >= 0 ? 'mt-2 mb-3' : ''}">
    <div class="overflow-y-auto rounded-lg border py-2 {o && wide ? 'max-h-[calc(100vh-5rem)]' : 'max-h-[60vh]'}">
      {#each lines as l, i (l.n)}
        {const m = $derived(marks[i])}
        <div class="relative flex font-mono text-[12.5px] leading-[21px] {m.key === 'only' && !m.blank ? 'bg-accent/10' : ''}">
          <span class="w-11 shrink-0 pr-3 text-right text-xs leading-[21px] text-mut tabular-nums select-none">{l.n}</span>
          <span class="min-h-[21px] min-w-0 flex-1 whitespace-pre-wrap wrap-anywhere {m.dim ? 'opacity-60' : ''}" style:padding-left="{indent(l) + 2}ch" style:text-indent="-2ch">{#each toks[i] ?? [] as k, j}<span class={k.c}>{j ? k.t : k.t.trimStart()}</span>{/each}</span>
          {#if m.word && !m.blank}<span class="w-[6.5rem] shrink-0 border-l-2 pr-2 pl-2 font-sans text-xs leading-[21px] {m.tone}" style:border-color="currentColor">{begins(i) ? m.word : ''}</span>{/if}
        </div>
      {/each}
    </div>
    <p class="mt-2 text-xs leading-relaxed text-mut">{#if way}The code as the example of way {picked + 1} ran it. <button class="text-accent hover:underline" onclick={() => (picked = -1)}>Show all</button>{:else if old}{o?.source ? 'The code as it was recorded.' : 'The code as it is now.'} Pick a way to see what it ran.{:else if o}Lines without a mark ran in a recorded call. Pick a way to see what it ran.{:else}No recorded call ran this code as it is now. {b.code.some((l) => l.is === 'reached') ? 'Lines without a mark are run by a test, by the coverage, or aren’t code.' : 'Lines without a mark aren’t code.'}{/if}</p>
  </section>
{/snippet}

<div class="mt-7 grid items-start gap-x-10 gap-y-6 {o && wide ? 'grid-cols-[minmax(0,1fr)_minmax(0,1.05fr)]' : ''}">
  {#if lines.length && (wide || !o)}{@render code()}{/if}
  {#if o}
    <div class="min-w-0">
      {#if o.ways.length}
        <h2 class="text-[19px] leading-tight font-semibold tracking-tight">{count(o.ways.length, 'way')} through it</h2>
        <p class="mt-1 text-[13px] leading-relaxed text-mut">Calls went the same way if the same pieces of the code began, however often, and if they ended alike. The first one shown has the shortest values, if there is one of which none was cut or hidden.</p>
        <ol class="mt-3 border-t">
          {#each o.ways.slice(0, most) as w, i}
            {const all = $derived(told([w.example, ...w.others]))}
            {const shown = $derived(open[i] ? all.slice(1) : all.slice(1, 1 + FEW))}
            <li class="border-b py-3">
              <button class="-mx-2.5 flex w-[calc(100%+1.25rem)] flex-wrap items-baseline gap-x-3 rounded-md px-2.5 py-1 hover:bg-surface {picked === i ? 'bg-accent/12' : ''}" aria-pressed={picked === i} title="{picked === i ? 'Show all of the code again' : 'Show in the code what it ran'}" onclick={() => (picked = picked === i ? -1 : i)}>
                <span class="font-semibold {bad(w.end) ? 'text-bad' : ''}">{i + 1}. {wayEnds(b, w)}</span>
                <span class="text-[13px] text-mut">{count(w.calls, 'call')}{w.tests?.length ? ' in ' + (w.tests.length > 2 ? count(w.tests.length, 'test') : w.tests.join(', ')) : ''}</span>
                {#if lines.length}<span class="ml-auto text-xs text-accent">{picked === i ? 'Hide what it ran' : 'What it ran'}</span>{/if}
              </button>
              {#if !wide && picked === i && lines.length}{@render code()}{/if}
              {#if w.only.length && o.ways.length > 1}<p class="mt-0.5 text-[13px] leading-relaxed text-mut">Ran {span(w.only)}, which not every way did</p>{/if}
              {#if w.twin}<p class="mt-0.5 text-[13px] leading-relaxed text-mut">Another way has the same lines. They differ in which parts of a line ran</p>{/if}
              {#if w.unsure.length}<p class="mt-0.5 text-[13px] leading-relaxed text-mut">Unknown whether it ran {span(w.unsure)}: {w.unsure[0].why}</p>{/if}
              <div class="-mx-2.5 mt-1.5">
                {@render call(all[0], true)}
                {#if w.example.recv || w.example.changed?.length}
                  <dl class="mt-1 px-2.5 font-mono text-xs leading-relaxed wrap-anywhere">
                    {#if w.example.recv}<div><dt class="inline font-sans text-mut">On {w.example.recv.name} =</dt>{' '}<dd class="inline"><Bits text={short(w.example.recv.value)} /></dd></div>{/if}
                    {#each w.example.changed ?? [] as c}<div><dt class="inline font-sans text-mut">At its end {c.name} =</dt>{' '}<dd class="inline"><Bits text={short(c.value)} /></dd></div>{/each}
                  </dl>
                {/if}
                {#each shown as t}{@render call(t, false)}{/each}
              </div>
              {#if all.length - 1 > FEW}<button class="-ml-2 {more}" aria-expanded={!!open[i]} onclick={() => (open[i] = !open[i])}>{open[i] ? 'Fewer' : `${(all.length - 1 - FEW).toLocaleString('en')} more with other values`}</button>{/if}
            </li>
          {/each}
        </ol>
        {#if o.ways.length > most}<button class="mt-1 -ml-2 {more}" onclick={() => (most = o.ways.length)}>{count(o.ways.length - most, 'more way')}{o.ways.slice(most).some((w) => bad(w.end)) ? ', some that failed' : ''}</button>{/if}
      {/if}

      {#if o.odd.length}
        <h2 class="mt-9 text-[19px] leading-tight font-semibold tracking-tight">Same arguments, another result</h2>
        <p class="mt-1 text-[13px] leading-relaxed text-mut">It can be as it should. Why it was, the recordings don't tell.</p>
        <ul class="mt-3 border-t">
          {#each o.odd as x}
            <li class="border-b py-3">
              {#if also(x)}<p class="mb-1 text-[13px] leading-relaxed text-mut">{also(x)}</p>{/if}
              <div class="-mx-2.5">{#each told(x.shots) as t}{@render call(t, false)}{#if t.s.recv && x.recv !== 'same'}<p class="px-2.5 pb-1.5 font-mono text-xs leading-relaxed wrap-anywhere"><span class="font-sans text-mut">On {t.s.recv.name} =</span>{' '}<Bits text={short(t.s.recv.value)} /></p>{/if}{/each}</div>
              {#if x.more}<p class="text-[13px] text-mut">And {count(x.more, 'more result')}.</p>{/if}
            </li>
          {/each}
        </ul>
        {#if o.oddMore}<p class="mt-2 text-[13px] text-mut">And {count(o.oddMore, 'more set')} of arguments with several results.</p>{/if}
      {/if}

      {#if o.errors.length}
        <h2 class="mt-9 text-[19px] leading-tight font-semibold tracking-tight">Errors that were seen</h2>
        <ul class="mt-3 border-t">
          {#each o.errors as e}
            {const to = $derived(link(e.at))}
            <li class="border-b py-2"><p class="font-mono text-[13px] leading-normal wrap-anywhere">{#if e.text}<Bits text={short(e.text)} />{:else}<span class="font-sans text-mut italic">The recording doesn't tell what</span>{/if}</p><p class="text-[13px] leading-relaxed text-mut">{ended(b, e.end)}, {count(e.calls, 'call')}{#if to}. <a class="text-accent hover:underline" href={to}>See {e.calls > 1 ? 'the first' : 'it'}</a>{/if}</p></li>
          {/each}
        </ul>
        {#if o.errorsMore}<p class="mt-2 text-[13px] text-mut">And {o.errorsMore} more.</p>{/if}
      {/if}
    </div>
    {#if !wide && picked < 0 && lines.length}{@render code()}{/if}
  {/if}
</div>
