<script lang="ts">
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import CircleHelp from '@lucide/svelte/icons/circle-question-mark';
  import CornerDownLeft from '@lucide/svelte/icons/corner-down-left';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import { tick } from 'svelte';
  import type { Row } from '../lib/rows';
  import { cut, isError, tidy } from '../lib/values';
  import { viewer } from '../lib/viewer.svelte';
  import Bits from './Bits.svelte';
  import Intro from './Intro.svelte';
  import Parts from './Parts.svelte';
  import Toks from './Toks.svelte';

  // One row of the Read view, with a rail for every call around it.
  let { row, rail }: { row: Row; rail: number } = $props();
  const M = $derived(viewer.M!), i = $derived(row.i), n = $derived(M.T.nodes[i]), f = $derived(i < 0 ? null! : M.fn(i));
  const here = $derived(i >= 0 && i === viewer.act), flash = $derived(!!row.at && row.at === viewer.flash);
  const fresh = $derived(viewer.fresh >= 0 && row.path.includes(viewer.fresh) && !(row.t === 'head' && i === viewer.fresh));
  const open = $derived(row.t === 'head' && row.open), bad = $derived(i >= 0 && M.failed(i));
  const tag = $derived.by(() => {
    if (row.t !== 'head') return '';
    return n.panic ? 'panicked' : bad && !open ? 'returned an error' : n.bg ? 'background goroutine, ran meanwhile' : n.go ? 'own goroutine, runs in parallel' : f.defer ? 'runs on the way out' : n.via ? 'called by ' + n.via.replace(/^.*\//, '') : !open && M.same[i] ? 'same path as before' : '';
  });
  const pill = 'inline rounded-full border border-transparent px-2 font-sans text-[12px] leading-[18px] text-mut transition-colors hover:border-mut/60 hover:text-ink focus-visible:border-mut/60 focus-visible:text-ink';
  // The button that was pressed goes away with the row, so the focus moves to what is there instead.
  const refocus = async (change: () => unknown, call: number) => { await change(); await tick(); viewer.reader?.focus?.(call); };
  const step = 'grid size-6 place-items-center rounded-md border text-mut transition-colors hover:bg-raised hover:text-ink';
</script>

<div class="group/row flex w-full items-stretch {flash ? 'flash' : ''} {fresh ? 'fresh' : ''}">
  {#each row.path as p (p)}<span aria-hidden="true" class="shrink-0 border-l-2 transition-colors {p === viewer.act ? 'border-accent' : 'border-line'}" style:width="{rail}px"></span>{/each}

  {#if row.t === 'intro'}<Intro />
  {:else if row.t === 'gap'}<div class="h-2.5"></div>
  {:else if row.t === 'head'}
    <div class="min-w-0 flex-1 border-y pt-1.5 pr-3 pb-1.5 pl-2 {here ? 'border-accent/25 bg-accent/8' : 'border-line/70 bg-surface'} {open ? '' : 'border-b-transparent'}">
      <div class="flex flex-wrap items-center gap-x-3">
        <button class="flex min-h-7 min-w-0 items-center gap-2 font-mono text-[14px] font-semibold wrap-anywhere" data-head={i} aria-expanded={open} onclick={() => viewer.toggle(i)}>
          <ChevronRight size={14} strokeWidth={2.5} class="shrink-0 text-mut transition-transform duration-150 motion-reduce:transition-none {open ? 'rotate-90' : ''}" />
          <span class="size-2 shrink-0 rounded-[3px]" style:background={M.hueOf(i)} title={M.pkg(i)} aria-hidden="true"></span>{M.label(i)}
        </button>
        <button class="font-mono text-[12px] text-mut underline-offset-3 wrap-anywhere hover:text-ink hover:underline" title="Show the whole file" onclick={() => viewer.show({ file: f.file, line: f.line })}>{f.file}:{f.line}</button>
        {#if tag}<span class="text-[12px] {n.panic || (bad && !open) ? 'font-semibold text-bad' : 'text-mut'}">{tag}</span>{/if}
        {#if i !== M.main}
          <button class="ml-auto flex min-h-6 items-center gap-1.5 rounded-md px-2 text-[12px] text-mut opacity-0 transition-opacity group-hover/row:opacity-100 hover:bg-raised hover:text-ink focus-visible:opacity-100 pointer-coarse:opacity-100" title={viewer.off(i) ? 'Hide this call again' : `Hide every call of ${M.full(i)} (h)`} onclick={() => refocus(() => viewer.hideCall(i), i)}><EyeOff size={13} />{viewer.off(i) ? 'Hide again' : 'Hide'}</button>
        {/if}
      </div>
      {#if row.note}<p class="mt-0.5 mb-1 max-w-[70ch] pl-[38px] text-[14px] leading-normal text-pretty text-ink/85">{row.note}</p>{/if}
    </div>
  {:else if row.t === 'code'}
    <button class="w-9 shrink-0 self-start pr-2.5 text-right font-mono text-[12px] leading-6 text-mut tabular-nums group-hover/row:text-ink hover:underline sm:w-12 sm:pr-3.5" aria-label="Open {f.file} at line {row.L}" tabindex={row.blank || row.after ? -1 : 0} onclick={() => viewer.show({ file: f.file, line: row.t === 'code' ? row.L : 0 })}>{row.blank ? '' : row.L}</button>
    <div class="code min-w-0 flex-1 pr-3 font-mono text-[13px] leading-6 wrap-anywhere whitespace-pre-wrap group-hover/row:bg-surface sm:text-[13.5px] {row.dim ? 'dim' : ''}" style:padding-left="{row.indent * 2 + 2}ch" style:text-indent={row.blank ? '0' : '-2ch'}
      >{#if !row.blank}<Toks toks={row.toks ?? M.code(f.file)[row.L - 1]} strip />{/if}{#if row.fold}{const fold = $derived(row.fold)}<button class="{pill} {row.blank ? '-ml-[2ch]' : 'ml-2'}" onclick={() => viewer.do(fold.act)}>{fold.text}</button>{#if fold.close}<span class="t-op ml-2">{fold.close}</span>{/if}{/if}{#each row.vals as [k, v] (k)}<button class="ml-2.5 inline rounded-[5px] px-1.5 text-[12px] leading-5 transition-colors {isError(v) ? 'bg-bad/10 hover:bg-bad/20' : 'bg-raised/80 hover:bg-raised'}" title="Show the full value" onclick={() => viewer.show({ name: k, value: v })}><span class="t-mut mr-[0.8ch]">{k}</span><Bits text={cut(tidy(v), viewer.small ? 60 : 100)} /></button>{/each}{#each row.hid as h (h.calls[0])}<button class="ml-2.5 inline rounded-[5px] px-1.5 text-[12px] leading-5 text-mut transition-colors hover:bg-raised hover:text-ink" title={h.calls.length > 1 ? 'Show these hidden calls' : 'Show this hidden call'} data-hid={h.calls.join(' ')} onclick={() => refocus(() => viewer.peekAt(h.calls), h.calls[0])}>+ {h.name}{h.calls.length > 1 ? ` ×${h.calls.length}` : ''}</button>{/each}</div>
  {:else if row.t === 'note'}
    {const k = $derived(row.note.kind)}
    <div class="my-1.5 mr-3 ml-3 flex min-w-0 max-w-[76ch] flex-1 gap-2.5 rounded-lg border px-3 py-2 sm:ml-12 {k === 'risk' ? 'border-warn/35 bg-warn/7' : k === 'fact' ? 'border-accent/25 bg-accent/5' : 'bg-surface'}">
      {#if k === 'risk'}<TriangleAlert size={16} class="mt-0.5 shrink-0 text-warn" />{:else if k === 'fact'}<CircleCheck size={16} class="mt-0.5 shrink-0 text-accent" />{:else}<CircleHelp size={16} class="mt-0.5 shrink-0 text-mut" />{/if}
      <p class="min-w-0 flex-1 text-[14px] leading-normal text-pretty">{#if k !== 'fact'}<span class="font-semibold {k === 'risk' ? 'text-warn' : 'text-mut'}">{k === 'risk' ? 'Possible problem' : 'Likely reason'}</span>{' '}{/if}<Parts parts={viewer.parts(row.note)} /></p>
    </div>
  {:else if row.t === 'round'}
    {const { prev, next } = $derived(row)}
    <div class="my-1 flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1 pr-3 pl-3 sm:pl-12">
      {#if prev || next}<button class="{step} aria-disabled:cursor-default aria-disabled:opacity-35" aria-disabled={!prev} aria-label="Previous round" onclick={() => prev && viewer.turn(prev)}><ChevronLeft size={14} /></button>{/if}
      {#if row.of > 1}<strong class="rounded-full bg-raised px-2.5 py-0.5 text-[12px] font-semibold tabular-nums">Round {row.n} of {row.of}</strong>{/if}
      {#if prev || next}<button class="{step} aria-disabled:cursor-default aria-disabled:opacity-35" aria-disabled={!next} aria-label="Next round" onclick={() => next && viewer.turn(next)}><ChevronRight size={14} /></button>{/if}
      <span class="font-mono text-[12px] wrap-anywhere"><Bits text={row.vals} /></span>
    </div>
  {:else if row.t === 'more'}
    <button class="min-h-10 flex-1 px-4 py-1.5 text-[13px] font-medium text-mut transition-colors hover:bg-surface hover:text-ink md:px-7 {i < 0 ? 'border-b' : ''}" onclick={() => row.t === 'more' && viewer.do(row.act)}>{row.text}</button>
  {:else}
    {const caller = $derived(n.up >= 0 ? M.fn(n.up) : null)}
    <div class="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2 pt-0.5 pr-3 pb-2.5 pl-3 text-[13px] leading-normal sm:pl-[26px]">
      <CornerDownLeft size={13} class="shrink-0 self-center {bad ? 'text-bad' : 'text-mut'}" aria-hidden="true" />
      <span class="font-medium {bad ? 'text-bad' : 'text-mut'}">{n.panic ? `Panicked at line ${n.panic}` : n.out.length ? (bad ? 'Returned an error' : 'Returned') : n.go ? 'Goroutine finished' : 'Done'}</span>
      {#if bad && !n.panic}<span class="font-mono text-[12px] wrap-anywhere"><Bits text={n.out.filter(isError).map((v) => cut(tidy(v), 160)).join(', ')} /></span>{/if}
      {#if caller && !n.go && !n.via}<button class="text-mut underline-offset-3 hover:text-ink hover:underline" onclick={() => viewer.go(n.up)}>back to {M.last(caller.file)}:{n.line || caller.line}</button>{/if}
    </div>
  {/if}
</div>

<style>
  .code > :global(*) { text-indent: 0; }
  /* Shown, but it didn't run here: no colours, still easy to read. */
  .dim, .dim :global([class*='t-']) { color: var(--mut); }
  .flash { animation: flash 1.8s ease-out; }
  .fresh { animation: fresh 0.22s cubic-bezier(0.2, 0.7, 0.2, 1); }
  @keyframes flash { 0%, 35% { background: color-mix(in oklab, var(--accent) 20%, transparent); } }
  @keyframes fresh { from { opacity: 0; transform: translateY(-8px); } }
  @media (prefers-reduced-motion: reduce) { .fresh { animation: none; } .flash { animation: none; background: color-mix(in oklab, var(--accent) 16%, transparent); } }
</style>
