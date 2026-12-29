<script lang="ts">
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import BookOpen from '@lucide/svelte/icons/book-open';
  import Check from '@lucide/svelte/icons/check';
  import MessageSquarePlus from '@lucide/svelte/icons/message-square-plus';
  import Copy from '@lucide/svelte/icons/copy';
  import Lightbulb from '@lucide/svelte/icons/lightbulb';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronUp from '@lucide/svelte/icons/chevron-up';
  import { onMount, tick } from 'svelte';
  import { prefersReducedMotion } from 'svelte/motion';
  import { fly } from 'svelte/transition';
  import { edge, grow, joined, snippets, type Line, type Span } from '../lib/around';
  import { chat } from '../lib/chat.svelte';
  import * as from from '../lib/context';
  import type { Model } from '../lib/model';
  import { enlarge } from '../lib/enlarge.svelte';
  import { nav } from '../lib/history.svelte';
  import { viewer } from '../lib/viewer.svelte';
  import type { Show } from '../lib/types';
  import Add from './Add.svelte';
  import Bits from './Bits.svelte';
  import Enlarge from './Enlarge.svelte';
  import Foreign from './Foreign.svelte';
  import OpenIn from './OpenIn.svelte';
  import Parts from './Parts.svelte';
  import Toks from './Toks.svelte';

  // A guided tour: one step at a time, its words beside the lines they talk about.
  const M = $derived(viewer.M!), steps = $derived(M.notes.story), k = $derived(viewer.step), step = $derived(steps[k]);
  const wide = $derived(viewer.w >= 900), ms = $derived(prefersReducedMotion.current ? 0 : 260);

  // A finding's story is told over two runs, and one step can show both.
  const desk = $derived(viewer.review), of = (w: Show) => desk?.model(w.in) ?? M, both = $derived(!!desk?.finding?.proof.after?.length);

  interface Part { j: number; show: Show; lines: Line[]; joined: boolean }
  // Lines that the reader added around a snippet, by step and place in it.
  let grown = $state.raw<Record<string, Span>>({});
  $effect(() => { void M; grown = {}; });
  const spans = $derived(step.show.map((w, j): Span => grown[k + ':' + j] || [w.from, w.to]));
  const parts = $derived.by((): Part[] => { const next = joined(step.show, spans), lines = snippets(of, step.show, spans, (w) => (of(w) === M ? viewer.gone : [])); return step.show.map((show, j) => ({ j, show, lines: lines[j], joined: next[j] })); });
  async function press(j: number, up: boolean, more: boolean) {
    const id = k + ':' + j; grown = { ...grown, [id]: grow(of, step.show, spans, j, up, more) };
    await tick();
    // The pressed button goes away at the end of the file. Its neighbour takes the focus.
    const el = document.activeElement; if (!el || el === document.body) (code || page)?.querySelector<HTMLElement>(`[data-grow="${id}:${up ? 'up' : 'down'}"]`)?.focus({ preventScroll: true });
  }
  const count = (n: number) => `${n} ${n === 1 ? 'line' : 'lines'}`;
  // Parts of the same call that follow each other share a card.
  const cards = $derived.by(() => {
    const out: { M: Model; call: number; parts: Part[] }[] = [];
    for (const p of parts) { const z = out[out.length - 1]; if (z?.call === p.show.call && z.M === of(p.show)) z.parts.push(p); else out.push({ M: of(p.show), call: p.show.call, parts: [p] }); }
    return out;
  });
  // Where a card's function opens in its file: at its start, or at what the card is about when that isn't in it.
  const start = (parts: Part[], line: number) => (parts.some((p) => p.lines.some((l) => l.L === line)) ? line : (parts.find((p) => p.show.mark?.length)?.show.mark![0] ?? parts[0].show.from));
  // Code of an inner function has its own place in Read, so go to the first line that is this call's.
  const read = (p: Part, call: number) => nav.visit(() => {
    desk?.enter(p.show.in);
    const n = M.T.nodes[call], lines = [...(p.show.mark || []), ...p.lines.filter((l) => l.L >= p.show.from && l.L <= p.show.to && M.raw(M.fn(call).file)[l.L - 1].trim()).map((l) => l.L)];
    void viewer.go(call, lines.find((L) => M.status(call, L, n.from, n.to + 1) === 'yes') || p.show.from);
  });

  let page: HTMLElement | undefined = $state(), prose: HTMLElement | undefined = $state(), code: HTMLElement | undefined = $state();
  let heading: HTMLElement | undefined = $state();
  // The new step takes the focus from what led to it, so it's read out and the scroll keys work. The code pane keeps it while it's being scrolled.
  $effect(() => {
    void k; const el = document.activeElement; if (!el || el === document.body || el.closest('[data-story]')) heading?.focus({ preventScroll: true });
  });
  $effect(() => {
    void k; if (prose) prose.scrollTop = 0; if (page) page.scrollTop = 0;
    const b = wide ? code : undefined, e = b?.querySelector<HTMLElement>('[data-mark]'); if (b) b.scrollTop = e ? Math.max(0, e.getBoundingClientRect().top - b.getBoundingClientRect().top + b.scrollTop - b.clientHeight / 3) : 0;
  });
  type Kept = { grown: Record<string, Span>; y: (number | undefined)[] };
  onMount(() => nav.keep('story', {
    save: (): Kept => ({ grown, y: [prose, code, page].map((e) => e?.scrollTop) }),
    restore: (was: Kept) => { grown = was.grown; void tick().then(() => [prose, code, page].forEach((e, j) => { if (e && was.y[j] !== undefined) e.scrollTop = was.y[j]; })); },
  }));
</script>

{#snippet words()}
  {#key k}
    <div in:fly={{ y: 10, duration: ms }}>
      <p class="text-[13px] text-mut tabular-nums">{k + 1} of {steps.length}</p>
      <h2 bind:this={heading} tabindex="-1" class="mt-1.5 outline-none text-[28px] leading-[1.15] font-semibold tracking-[-0.015em] text-balance max-[900px]:text-2xl">{step.title}</h2>
      <p class="mt-4 text-[17px] leading-[1.65] text-pretty whitespace-pre-line max-[900px]:text-base"><Parts parts={viewer.parts(step)} /></p>
      {#if step.why}
        <div class="mt-6 flex gap-3 rounded-lg bg-surface px-4 py-3">
          <Lightbulb size={16} class="mt-1 shrink-0 text-mut" aria-hidden="true" />
          <p class="min-w-0 text-[15px] leading-[1.6] text-pretty"><span class="font-medium text-mut">Likely reason</span>{' '}<Parts parts={viewer.parts({ text: step.why, evidence: step.evidence })} /></p>
        </div>
      {/if}
    </div>
  {/key}
{/snippet}

{#snippet more(j: number, up: boolean)}
  {const at = $derived(spans[j]), e = $derived(edge(of, step.show, spans, j, up)), n = $derived(e.next), added = $derived(e.added), where = $derived(up ? 'above' : 'below')}
  {#if n || added}
    <div class="flex flex-wrap items-center gap-1 pl-9 font-sans text-xs text-mut max-[700px]:pl-7">
      {#if n}<button data-grow="{k}:{j}:{up ? 'up' : 'down'}" class="flex h-6 items-center gap-1 rounded px-1.5 hover:bg-raised hover:text-ink" aria-label="Show {count(n)} {where}, {up ? `from line ${at[0] - n}` : `to line ${at[1] + n}`}" onclick={() => press(j, up, true)}>{#if up}<ChevronUp size={13} aria-hidden="true" />{:else}<ChevronDown size={13} aria-hidden="true" />{/if}{count(n)} {where}</button>{/if}
      {#if added}<button data-grow="{k}:{j}:{up ? 'up' : 'down'}" class="h-6 rounded px-1.5 hover:bg-raised hover:text-ink" aria-label="Hide the {count(added)} added {where}" onclick={() => press(j, up, false)}>Hide {count(added)}</button>{/if}
    </div>
  {/if}
{/snippet}

{#snippet blocks()}
  {#key k}
    <div class="space-y-5" in:fly={{ y: 14, duration: ms, delay: ms / 5 }}>
      {#each cards as g}
        {const M = $derived(g.M)}
        {const f = $derived(M.fn(g.call))}
        <section aria-label={M.label(g.call)} class="overflow-hidden rounded-lg border bg-bg" {@attach enlarge.pane({ name: 'Code of this step' })}>
          <header class="flex flex-wrap items-center gap-x-3 gap-y-0.5 border-b bg-surface py-1.5 pr-1.5 pl-3.5 in-data-enlarged:sticky in-data-enlarged:top-0 in-data-enlarged:z-10">
            <span class="size-2 shrink-0 rounded-full" style:background={M.hueOf(g.call)} aria-hidden="true"></span>
            <button class="font-mono text-[13.5px] font-semibold decoration-1 underline-offset-3 wrap-anywhere hover:underline" title="Show the function in its file" onclick={() => viewer.code(g.call, M, start(g.parts, f.line))}>{M.label(g.call)}</button>
            <span class="font-mono text-xs text-mut wrap-anywhere">{f.file}:{(g.parts.flatMap((p) => p.lines).find((l) => !l.out) ?? g.parts[0].lines[0]).L}</span>
            {#if both}<span class="text-xs font-medium text-mut">{g.parts[0].show.in === 'after' ? 'with the fix' : 'as it is'}</span>{/if}<Foreign file={f.file} from={g.parts[0].show.from} to={g.parts[g.parts.length - 1].show.to} {M} />
            {#if M.T.nodes[g.call].bg}<span class="text-xs text-mut">on a background {M.T.lang.task}</span>{/if}
            <div class="ml-auto flex shrink-0 items-center gap-1"><Add what={() => from.call(g.call, M)} name={M.label(g.call)} />
            <button class="flex h-7 items-center gap-1.5 rounded-md px-2 text-[13px] font-medium text-mut hover:bg-raised hover:text-ink" onclick={() => read(g.parts[0], g.call)}><BookOpen size={14} aria-hidden="true" />Open in Read</button>
            <OpenIn file={f.file} line={g.parts[0].show.mark?.[0] ?? g.parts[0].show.from} {M} />
            <Enlarge /></div>
          </header>
          <div class="py-2">
            {#each g.parts as p, x (p.j)}
              {#if x && !p.joined}<div role="separator" aria-label="Lines left out" class="my-1.5 flex items-center gap-3 pl-6 text-mut"><span class="leading-none" aria-hidden="true">⋯</span><span class="h-px flex-1 bg-line"></span></div>{/if}
              {@render more(p.j, true)}
              {#each p.lines as l (l.L)}
                {#if l.note}<div class="border-l-[3px] border-dotted border-mut/50 bg-surface py-1 pl-[45px] font-sans text-xs text-mut max-[700px]:pl-[37px]">Around {M.label(g.call)}, for context</div>{/if}
                <div data-mark={l.on ? '' : undefined} title={l.out ? 'Not part of this call, only shown for context' : undefined} data-file={f.file} data-line={l.L} data-call={g.call} data-run={from.runOf(M)} class="relative flex font-mono text-[13.5px] leading-6 max-[700px]:text-[12.5px] {l.on ? 'bg-accent/12 before:absolute before:inset-y-0 before:left-0 before:w-[3px] before:bg-accent' : l.out ? 'bg-surface before:absolute before:inset-y-0 before:left-0 before:border-l-[3px] before:border-dotted before:border-mut/50' : ''} {chat.marked(f.file, l.L, g.call, M) ? 'bg-accent/25' : ''}">
                  <span class="w-12 shrink-0 pr-3 text-right text-xs leading-6 tabular-nums select-none max-[700px]:w-10 {l.on ? 'font-medium text-ink' : 'text-mut'}">{l.L}</span>
                  <div class="min-w-0 flex-1 pr-3 whitespace-pre-wrap wrap-anywhere {l.ran ? '' : 'unrun'}" style:padding-left="{l.indent * 2 + 2}ch" style:text-indent="-2ch"><Toks toks={M.code(f.file)[l.L - 1] || []} strip {M} />{#each l.vals as v}<button class="ml-3 inline rounded bg-bg box-decoration-clone px-1.5 py-0.5 text-xs indent-0 ring-1 ring-line hover:ring-mut {v.bad ? 'text-bad' : ''}" title="Show the full value" onclick={() => viewer.show({ name: v.n === '→' ? 'What the call returned' : v.n, value: v.full, call: g.call })}><span class="mr-[0.8ch] text-mut">{v.n}</span>{#if v.bad}{v.t}{:else}<Bits text={v.t} />{/if}</button>{/each}{#if l.first}<span class="ml-3 rounded-full border border-dashed border-mut/60 px-2 font-sans text-xs leading-5 text-mut">didn't run</span>{/if}</div>
                </div>
              {/each}
              {@render more(p.j, false)}
            {/each}
          </div>
        </section>
      {/each}
    </div>
  {/key}
{/snippet}

{#snippet progress()}
  <div class="flex shrink-0 gap-1" aria-hidden="true">
    {#each steps as s, j}<button tabindex="-1" title={s.title} class="group -my-2 flex-1 py-2" onclick={() => viewer.toStep(j)}><span class="block h-[3px] rounded-full transition-colors duration-300 {j <= k ? 'bg-accent' : 'bg-line group-hover:bg-mut'}"></span></button>{/each}
  </div>
{/snippet}

{#snippet controls()}
  <!-- Next is always last, so that it stays under the pointer from step to step. -->
  <div class="@container shrink-0 border-t bg-bg pr-4 pl-5.5 max-[900px]:px-2"><div class="flex items-center gap-1 py-2">
    {#if k > 0}<button class="flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-medium text-mut hover:bg-raised hover:text-ink pointer-coarse:h-10 pointer-coarse:px-3" title="Previous step (left arrow)" onclick={() => viewer.toStep(k - 1)}><ArrowLeft size={15} aria-hidden="true" />Back</button>{:else if desk}<button class="flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-medium text-mut hover:bg-raised hover:text-ink pointer-coarse:h-10 pointer-coarse:px-3" title="The finding (left arrow)" onclick={() => desk.go({ view: 'finding' })}><ArrowLeft size={15} aria-hidden="true" />Finding</button>{/if}
    <span class="flex-1"></span>
    {#if chat.on}<button class="flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-medium text-mut hover:bg-raised hover:text-ink pointer-coarse:h-10 pointer-coarse:px-3" title="Ask about this step (c)" aria-label="Ask about this step" onclick={() => chat.add(from.step(k))}><MessageSquarePlus size={15} aria-hidden="true" /><span class="hidden @min-[400px]:inline">Ask</span></button>{:else}
    <button class="flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-medium text-mut hover:bg-raised hover:text-ink pointer-coarse:h-10 pointer-coarse:px-3" title="Copies a prompt for any coding agent: what this step shows and how to look it up. Add your question" aria-label={viewer.copied === 'ask' ? 'Copied' : 'Copy as prompt'} onclick={() => viewer.ask()}>
      {#if viewer.copied === 'ask'}<Check size={15} aria-hidden="true" />{:else}<Copy size={15} aria-hidden="true" />{/if}<span class="hidden @min-[460px]:inline">{viewer.copied === 'ask' ? 'Copied' : 'Copy as prompt'}</span>
    </button>{/if}
    {#if k < steps.length - 1}
      <button class="flex h-8 min-w-0 items-center gap-2 rounded-md px-3 text-[13px] font-medium pointer-coarse:h-10 ml-1 bg-accent text-accent-ink hover:brightness-110" title="Next step (right arrow)" onclick={() => viewer.toStep(k + 1)}><span class="truncate">Next: {steps[k + 1].title}</span><ArrowRight size={15} class="shrink-0" aria-hidden="true" /></button>
    {:else if desk}{const next = $derived(desk.good[desk.at + 1])}<button class="flex h-8 min-w-0 items-center gap-2 rounded-md px-3 text-[13px] font-medium pointer-coarse:h-10 ml-1 border hover:bg-surface" onclick={() => (next ? desk.go({ id: next.id }) : desk.leave())}><span class="truncate">{next ? 'Next finding: ' + next.title : 'All findings'}</span><ArrowRight size={15} class="shrink-0" aria-hidden="true" /></button>{/if}
  </div></div>
{/snippet}

{#if step}
  {#if wide}
    <main class="flex min-w-0 flex-1">
      <article data-story class="flex w-[clamp(360px,38%,580px)] shrink-0 flex-col border-r" {@attach enlarge.pane({ name: 'The story', shows: ['at'], inner: true })}>
        <div class="flex shrink-0 items-center gap-3 pt-3.5 pr-4 pl-8"><div class="min-w-0 flex-1">{@render progress()}</div><Enlarge /></div>
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <div bind:this={prose} tabindex="0" role="region" aria-label="The story" class="min-h-0 -outline-offset-2 flex-1 overflow-y-auto px-8 pt-5 pb-8 in-data-enlarged:px-[max(2rem,calc(50%-21rem))]">
          {@render words()}
          <nav aria-label="Steps of the story" class="mt-9 -mx-2.5 border-t pt-4">
            {#each steps as s, j}
              <button aria-current={j === k ? 'step' : undefined} class="flex w-full items-baseline gap-3 rounded-md px-2.5 py-1.5 text-sm hover:bg-surface {j === k ? 'bg-raised font-semibold' : j < k ? '' : 'text-mut'}" onclick={() => viewer.toStep(j)}>
                <span class="w-5 shrink-0 text-right font-normal text-mut tabular-nums">{j + 1}</span><span>{s.title}</span>
              </button>
            {/each}
          </nav>
        </div>
        {@render controls()}
      </article>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div bind:this={code} tabindex="0" role="region" aria-label="The code of this step" class="min-w-0 -outline-offset-2 flex-1 overflow-y-auto bg-surface/60 p-6 pb-24" {@attach enlarge.pane({ name: 'The code of this step', shows: ['at'] })}>{@render blocks()}</div>
    </main>
  {:else}
    <main data-story class="flex min-w-0 flex-1 flex-col" {@attach enlarge.pane({ name: 'The story', shows: ['at'], inner: true })}>
      <div class="flex shrink-0 items-center gap-2 pt-1.5 pr-2 pl-4"><div class="min-w-0 flex-1">{@render progress()}</div><Enlarge /></div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div bind:this={page} tabindex="0" role="region" aria-label="The story and its code" class="min-h-0 -outline-offset-2 flex-1 overflow-y-auto">
        <article class="px-4 pt-4 pb-6">{@render words()}</article>
        <div class="px-2 pb-8">{@render blocks()}</div>
      </div>
      {@render controls()}
    </main>
  {/if}
{/if}

<style>
  /* Known by its lack of colour and its label, not by being faint. */
  .unrun :global([class^='t-']), .unrun { color: var(--mut); }
</style>
