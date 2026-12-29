<script lang="ts">
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import BookOpen from '@lucide/svelte/icons/book-open';
  import Check from '@lucide/svelte/icons/check';
  import Copy from '@lucide/svelte/icons/copy';
  import Lightbulb from '@lucide/svelte/icons/lightbulb';
  import { prefersReducedMotion } from 'svelte/motion';
  import { fly } from 'svelte/transition';
  import { viewer } from '../lib/viewer.svelte';
  import { brief, cut, isError, tidy } from '../lib/values';
  import type { Show } from '../lib/types';
  import Bits from './Bits.svelte';
  import Parts from './Parts.svelte';
  import Toks from './Toks.svelte';

  // A guided tour: one step at a time, its words beside the lines they talk about.
  const M = $derived(viewer.M!), steps = $derived(M.notes.story), k = $derived(viewer.step), step = $derived(steps[k]);
  const wide = $derived(viewer.w >= 900), ms = $derived(prefersReducedMotion.current ? 0 : 260);

  interface Line { L: number; on: boolean; ran: boolean; indent: number; first: boolean; vals: { n: string; t: string; full: string; bad: boolean }[] }
  interface Part { show: Show; lines: Line[] }
  const ranAt = (i: number, L: number) => M.status(i, L, M.T.nodes[i].from, M.T.nodes[i].to + 1) !== 'no';
  const part = (w: Show): Part => {
    const n = M.T.nodes[w.call], f = M.fn(w.call), raw = M.raw(f.file), marks = w.mark || [];
    const all = Array.from({ length: w.to - w.from + 1 }, (_, d) => w.from + d), base = Math.min(...all.filter((L) => raw[L - 1]?.trim()).map((L) => M.tabs(f.file, L)));
    return { show: w, lines: all.map((L) => {
      const on = marks.includes(L), ran = ranAt(w.call, L), o: Record<string, string> = {};
      if (on) for (const v of n.vals) if (v.line === L) v.n.forEach((name, q) => { o[name] = v.v[q]; });
      const said = Object.entries(o);
      // A line that sets nothing can still have called something: what came back stands for it.
      const back = on && !said.length ? M.kids[w.call].filter((k) => M.T.nodes[k].line === L && !viewer.gone[k] && !M.T.nodes[k].go).at(-1) : undefined;
      if (back !== undefined) said.push(...M.T.nodes[back].out.map((v): [string, string] => ['→', v]));
      // Only the words that help beside a line: a press shows all of it.
      const vals = said.map(([name, v]) => ({ n: name, t: isError(v) ? cut(tidy(v), 60) : brief(tidy(v)), full: v, bad: isError(v) })).filter((x) => x.t);
      return { L, on, ran, first: !ran && (L === w.from || ranAt(w.call, L - 1)), indent: Math.max(0, M.tabs(f.file, L) - base), vals };
    }) };
  };
  // Parts of the same call that follow each other share a card.
  const cards = $derived.by(() => {
    const out: { call: number; parts: Part[] }[] = [];
    for (const w of step.show) { const z = out[out.length - 1]; if (z?.call === w.call) z.parts.push(part(w)); else out.push({ call: w.call, parts: [part(w)] }); }
    return out;
  });
  // Code of an inner function has its own place in Read, so go to the first line that is this call's.
  const read = (p: Part, call: number) => {
    const n = M.T.nodes[call], lines = [...(p.show.mark || []), ...p.lines.filter((l) => M.raw(M.fn(call).file)[l.L - 1].trim()).map((l) => l.L)];
    void viewer.go(call, lines.find((L) => M.status(call, L, n.from, n.to + 1) === 'yes') || p.show.from);
  };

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

{#snippet blocks()}
  {#key k}
    <div class="space-y-5" in:fly={{ y: 14, duration: ms, delay: ms / 5 }}>
      {#each cards as g}
        {const f = $derived(M.fn(g.call))}
        <section aria-label={M.label(g.call)} class="overflow-hidden rounded-lg border bg-bg">
          <header class="flex flex-wrap items-center gap-x-3 gap-y-0.5 border-b bg-surface py-1.5 pr-1.5 pl-3.5">
            <span class="size-2 shrink-0 rounded-full" style:background={M.hueOf(g.call)} aria-hidden="true"></span>
            <span class="font-mono text-[13.5px] font-semibold wrap-anywhere">{M.label(g.call)}</span>
            <span class="font-mono text-xs text-mut wrap-anywhere">{f.file}:{g.parts[0].show.from}</span>
            {#if M.T.nodes[g.call].bg}<span class="text-xs text-mut">on a background goroutine</span>{/if}
            <button class="ml-auto flex h-7 items-center gap-1.5 rounded-md px-2 text-[13px] font-medium text-mut hover:bg-raised hover:text-ink" onclick={() => read(g.parts[0], g.call)}><BookOpen size={14} aria-hidden="true" />Open in Read</button>
          </header>
          <div class="py-2">
            {#each g.parts as p, j}
              {#if j}<div role="separator" aria-label="Lines left out" class="my-1.5 flex items-center gap-3 pl-6 text-mut"><span class="leading-none" aria-hidden="true">⋯</span><span class="h-px flex-1 bg-line"></span></div>{/if}
              {#each p.lines as l}
                <div data-mark={l.on ? '' : undefined} class="relative flex font-mono text-[13.5px] leading-6 max-[700px]:text-[12.5px] {l.on ? 'bg-accent/12 before:absolute before:inset-y-0 before:left-0 before:w-[3px] before:bg-accent' : ''}">
                  <span class="w-12 shrink-0 pr-3 text-right text-xs leading-6 tabular-nums select-none max-[700px]:w-10 {l.on ? 'font-medium text-ink' : 'text-mut'}">{l.L}</span>
                  <div class="min-w-0 flex-1 pr-3 whitespace-pre-wrap wrap-anywhere {l.ran ? '' : 'unrun'}" style:padding-left="{l.indent * 2 + 2}ch" style:text-indent="-2ch"><Toks toks={M.code(f.file)[l.L - 1] || []} strip />{#each l.vals as v}<button class="ml-3 inline rounded bg-bg box-decoration-clone px-1.5 py-0.5 text-xs indent-0 ring-1 ring-line hover:ring-mut {v.bad ? 'text-bad' : ''}" title="Show the full value" onclick={() => viewer.show({ name: v.n === '→' ? 'What the call returned' : v.n, value: v.full })}><span class="mr-[0.8ch] text-mut">{v.n}</span>{#if v.bad}{v.t}{:else}<Bits text={v.t} />{/if}</button>{/each}{#if l.first}<span class="ml-3 rounded-full border border-dashed border-mut/60 px-2 font-sans text-xs leading-5 text-mut">didn't run</span>{/if}</div>
                </div>
              {/each}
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
  <div class="flex shrink-0 items-center gap-2 border-t bg-bg px-8 py-3 max-[900px]:px-4">
    {#if k > 0}<button class="flex h-10 items-center gap-2 rounded-lg border px-3 font-medium hover:bg-surface" title="Previous step (left arrow)" onclick={() => viewer.toStep(k - 1)}><ArrowLeft size={16} aria-hidden="true" />Back</button>{/if}
    {#if k < steps.length - 1}
      <button class="flex h-10 min-w-0 flex-1 items-center justify-between gap-2 rounded-lg bg-accent px-4 font-medium text-accent-ink hover:brightness-110" title="Next step (right arrow)" onclick={() => viewer.toStep(k + 1)}><span class="truncate">Next: {steps[k + 1].title}</span><ArrowRight size={16} class="shrink-0" aria-hidden="true" /></button>
    {:else}<span class="flex-1"></span>{/if}
    <button class="flex h-10 shrink-0 items-center gap-2 rounded-lg border px-3 font-medium hover:bg-surface" title="Copies a prompt about this step for Claude Code" aria-label={wide ? undefined : 'Copy for Claude'} onclick={() => viewer.ask()}>
      {#if viewer.copied === 'ask'}<Check size={16} aria-hidden="true" />{:else}<Copy size={16} aria-hidden="true" />{/if}{#if viewer.w >= 1180}{viewer.copied === 'ask' ? 'Copied' : 'Copy for Claude'}{/if}
    </button>
  </div>
{/snippet}

{#if step}
  {#if wide}
    <main class="flex min-w-0 flex-1">
      <article data-story class="flex w-[clamp(360px,38%,580px)] shrink-0 flex-col border-r">
        <div class="shrink-0 px-8 pt-5">{@render progress()}</div>
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <div bind:this={prose} tabindex="0" role="region" aria-label="The story" class="min-h-0 -outline-offset-2 flex-1 overflow-y-auto px-8 pt-6 pb-8">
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
      <div bind:this={code} tabindex="0" role="region" aria-label="The code of this step" class="min-w-0 -outline-offset-2 flex-1 overflow-y-auto bg-surface/60 p-6 pb-24">{@render blocks()}</div>
    </main>
  {:else}
    <main data-story class="flex min-w-0 flex-1 flex-col">
      <div class="shrink-0 px-4 pt-3">{@render progress()}</div>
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
