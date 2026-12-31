<script lang="ts">
  import { onMount } from 'svelte';
  import { ChevronRight, CircleCheck, CircleDashed, TriangleAlert } from '@lucide/svelte';
  import { licences } from '../lib/licences.svelte';
  import { viewer } from '../lib/viewer.svelte';
  import { flags, held, kindOf } from '../lib/review.svelte';
  import { finding } from '../lib/context';
  import { chat } from '../lib/chat.svelte';
  import { enlarge } from '../lib/enlarge.svelte';
  import Add from './Add.svelte';
  import ChatButton from './ChatButton.svelte';
  import Enlarge from './Enlarge.svelte';
  import ShelfButton from './ShelfButton.svelte';
  import Themes from './Themes.svelte';

  // All findings of a review: those that runs prove, and apart from them those that nothing proves.
  const desk = $derived(viewer.review!), good = $derived(desk.good), rest = $derived(desk.rest), ran = $derived(good.filter((f) => f.proof.here).length), foreign = $derived(good.length - ran);
  const commits = $derived([...new Set(good.map((f) => f.proof.git?.commit.slice(0, 7)).filter(Boolean))]);
  const ink = (s: string) => (s === 'high' ? 'text-bad' : s === 'medium' ? 'text-warn' : 'text-mut');
  let list: HTMLElement, box: HTMLElement;
  const items = () => [...list.querySelectorAll<HTMLElement>('[data-finding]')];
  // Coming back, the reader is where they left. The first time only the keys need the focus.
  onMount(() => { const at = desk.last && items().find((e) => e.dataset.finding === desk.last); if (at) { at.focus({ preventScroll: true }); at.scrollIntoView({ block: 'nearest' }); } else box.focus({ preventScroll: true }); });
  function key(e: KeyboardEvent) {
    const d = ({ ArrowDown: 1, j: 1, ArrowUp: -1, k: -1 } as Record<string, number>)[e.key], all = items(); if (!d || !all.length || e.defaultPrevented || (e.target as Element | null)?.closest?.('[data-chat]') || e.metaKey || e.ctrlKey || e.altKey) return;
    e.preventDefault(); all[Math.max(0, Math.min(all.length - 1, all.indexOf(document.activeElement as HTMLElement) + d))].focus();
  }
</script>

<svelte:window onkeydown={key} />

<div bind:this={box} tabindex="-1" class="min-h-0 flex-1 overflow-y-auto outline-none" {@attach enlarge.pane({ name: 'Findings', inner: true })}>
  <main class="mx-auto max-w-[860px] px-4 pt-8 pb-24 sm:px-8 sm:pt-12">
    <header class="flex items-start gap-4">
      <div class="min-w-0 flex-1">
        <h1 class="text-[28px] leading-tight font-semibold tracking-[-0.015em] text-balance">{desk.R.title}</h1>
        <p class="mt-2 text-[15px] leading-relaxed text-mut">{ran ? `${ran} ${ran === 1 ? 'finding was' : 'findings were'} proven by running the code and recording it.` : foreign ? '' : rest.length ? 'No finding is proven yet.' : 'This review has no findings yet.'}{rest.length && good.length ? ` ${rest.length} more ${rest.length === 1 ? 'is' : 'are'} not proven.` : ''}</p>
        <p class="mt-1 font-mono text-xs text-mut wrap-anywhere">{desk.R.root}{commits.length ? ' at ' + commits.join(', ') : ''}</p>
      </div>
      <ShelfButton /><ChatButton /><Themes />{#if chat.on && chat.open}<Enlarge class="size-8!" />{/if}
    </header>
    {#if foreign}
      <p role="note" class="mt-6 flex gap-2.5 rounded-lg border border-warn/60 bg-warn/6 px-4 py-3 text-[15px] leading-relaxed"><TriangleAlert size={16} class="mt-1 shrink-0 text-warn" aria-hidden="true" /><span class="min-w-0">
        <strong class="font-semibold">{foreign === 1 && !ran ? 'Nobody has checked this finding here.' : foreign === good.length ? `Nobody has checked these ${foreign} findings here.` : `Nobody has checked ${foreign} of these findings here.`}</strong>
        The machine that wrote this page didn't run {foreign === 1 ? 'it' : 'them'}, so what follows is only what the file says, and it can be made up. <code class="font-mono text-[13px]">codetrace review verify</code> checks it. That runs the tests in the file, so read them first.</span></p>
    {/if}

    {#if !good.length}
      <section aria-labelledby="next" class="mt-8 rounded-lg border bg-surface px-5 py-4 text-[15px] leading-relaxed">
        <h2 id="next" class="font-semibold">What to do next</h2>
        <ol class="mt-2 list-decimal space-y-1.5 pl-5">
          <li>Run a test that shows a problem: <code class="font-mono text-[13px] wrap-anywhere">codetrace review run ID -run TestName -add DIR</code></li>
          <li>Say what the run shows, in a file: <code class="font-mono text-[13px] wrap-anywhere">codetrace review add FILE</code></li>
          <li>Open this page again: <code class="font-mono text-[13px] wrap-anywhere">codetrace review view</code></li>
        </ol>
        <p class="mt-3 text-mut">If the review isn't in <code class="font-mono text-[13px]">review.json</code>, name its file with <code class="font-mono text-[13px]">-t</code>. How to write a finding: <code class="font-mono text-[13px]">codetrace guide review</code></p>
      </section>
    {/if}

    <ol bind:this={list} class={good.length ? 'mt-8 border-t' : ''}>
      {#each good as f (f.id)}
        {const p = $derived(f.proof)}
        <li class="flex items-center gap-1 border-b">
          <button data-finding={f.id} class="group flex min-w-0 flex-1 items-center gap-4 rounded-md px-3 py-4 -outline-offset-2 hover:bg-surface focus-visible:bg-surface" onclick={() => desk.go({ id: f.id })}>
            <span class="min-w-0 flex-1">
              <span class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[13px]">
                <span class="font-semibold {ink(f.severity)}">{kindOf(f)}</span>
                <span class="flex items-center gap-1.5 {p.held < p.runs || !p.here ? 'text-warn' : 'text-mut'}">{#if p.here}<CircleCheck size={14} aria-hidden="true" />{:else}<CircleDashed size={14} aria-hidden="true" />{/if}{held(p)}{p.now ? '' : ', no fix was run'}</span>
              </span>
              <span class="mt-1 block text-[17px] leading-snug font-semibold text-pretty">{f.title}</span>
              <span class="mt-1.5 block font-mono text-[13px] leading-relaxed wrap-anywhere"><span class="text-mut">{p.what}</span> <span class="font-semibold text-bad">{p.got}</span><span class="text-mut">, expected</span> {p.want}{#if p.now}<span class="text-mut">, with the fix</span> <span class="font-semibold">{p.now}</span>{/if}</span>
              {#if flags(f).length}<span class="mt-1.5 flex items-center gap-1.5 text-[13px] text-mut"><TriangleAlert size={13} class="shrink-0 text-warn" aria-hidden="true" />{flags(f).join(' · ')}</span>{/if}
            </span>
            <ChevronRight size={18} class="shrink-0 text-mut group-hover:text-ink" aria-hidden="true" />
          </button>
          <Add what={() => finding(f)} name={f.title} />
        </li>
      {/each}
    </ol>

    {#if rest.length}
      <section aria-labelledby="unproven" class="mt-12">
        <h2 id="unproven" class="text-[17px] font-semibold">Not proven</h2>
        <p class="mt-1 text-mut">No run shows these, so take them as guesses.</p>
        <ul class="mt-3 space-y-px">
          {#each rest as f (f.id)}
            <li class="flex gap-3 border-t border-dashed px-3 py-3">
              <CircleDashed size={16} class="mt-0.5 shrink-0 text-mut" aria-hidden="true" />
              <div class="min-w-0"><p class="text-[15px] font-medium">{f.title || f.id}</p><p class="mt-0.5 text-[13px] leading-normal text-mut wrap-anywhere">{f.proof.reason || 'It was never run.'}</p></div>
              <span class="ml-auto"></span><Add what={() => finding(f)} name={f.title || f.id} />
            </li>
          {/each}
        </ul>
      </section>
    {/if}
    <button class="mt-12 text-xs text-mut hover:text-ink" onclick={() => licences.show()}>Licences</button>
  </main>
</div>
