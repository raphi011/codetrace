<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import type { Span } from '../lib/around';
  import { enlarge } from '../lib/enlarge.svelte';
  import { nav } from '../lib/history.svelte';
  import { viewer } from '../lib/viewer.svelte';
  import Enlarge from './Enlarge.svelte';
  import Step from './Step.svelte';

  // A guided tour, read from top to bottom: all steps in one column. The current step is the one at the top of the window.
  const steps = $derived(viewer.M!.notes.story), k = $derived(viewer.step);
  let grown = $state.raw<Record<string, Span>>({});
  let page: HTMLElement | undefined = $state(), room = $state(0), high = $state(0), width = $state(0);

  const sections = () => [...(page?.querySelectorAll<HTMLElement>('[data-step]') ?? [])];
  const top = (el: HTMLElement) => el.getBoundingClientRect().top - page!.getBoundingClientRect().top;
  // A step begins a little before its title reaches the edge. Less than the height of any step, so one that was gone to is the current one.
  const EDGE = 80;
  function look() { if (!page) return; const all = sections(); let j = 0; while (j + 1 < all.length && top(all[j + 1]) <= EDGE) j++; viewer.see(j); }
  // Going to a step scrolls to it, and scrolling to one doesn't. It takes the focus from what led to it, so it's read out and the scroll keys work.
  $effect(() => {
    void viewer.told; const el = page && untrack(() => sections()[viewer.step]); if (!el) return;
    page!.scrollTop += top(el); const was = document.activeElement;
    if (!was || was === document.body || was.closest('[data-story]')) el.querySelector<HTMLElement>('h2')?.focus({ preventScroll: true });
  });
  type Kept = { grown: Record<string, Span>; y?: number };
  onMount(() => nav.keep('story', {
    save: (): Kept => ({ grown, y: page?.scrollTop }),
    restore: (was: Kept) => { grown = was.grown; void tick().then(() => { if (page && typeof was.y === 'number') page.scrollTop = was.y; }); },
  }));
</script>

{#snippet progress()}
  <div class="flex shrink-0 gap-1" aria-hidden="true">
    {#each steps as s, j}<button tabindex="-1" title={s.title} class="group -my-2 flex-1 py-2" onclick={() => viewer.toStep(j)}><span class="block h-[3px] rounded-full transition-colors duration-300 {j <= k ? 'bg-accent' : 'bg-line group-hover:bg-mut'}"></span></button>{/each}
  </div>
{/snippet}

<main data-story bind:clientWidth={room} class="flex min-w-0 flex-1 flex-col" {@attach enlarge.pane({ name: 'The story', shows: ['at'], inner: true })}>
  <div class="flex shrink-0 items-center gap-3 pt-2 pr-2 pl-4"><div class="min-w-0 flex-1">{@render progress()}</div><Enlarge /></div>
  <div class="flex min-h-0 flex-1">
    {#if room >= 1080}
      <nav aria-label="Steps of the story" class="w-64 shrink-0 overflow-y-auto px-2 pt-6 pb-8">
        {#each steps as s, j}
          <button aria-current={j === k ? 'step' : undefined} class="flex w-full items-baseline gap-2.5 rounded-md px-2 py-1.5 text-left text-[13px] leading-snug hover:bg-surface {j === k ? 'bg-raised font-semibold' : 'text-mut'}" onclick={() => viewer.toStep(j)}>
            <span class="w-4 shrink-0 text-right font-normal text-mut tabular-nums">{j + 1}</span><span>{s.title}</span>
          </button>
        {/each}
      </nav>
    {/if}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div bind:this={page} bind:clientHeight={high} bind:clientWidth={width} onscroll={look} tabindex="0" role="region" aria-label="The story and its code" class="min-w-0 -outline-offset-2 flex-1 overflow-y-auto">
      {#each steps as step, j (j)}
        <!-- The last one fills the window, so that it can reach the top, too. -->
        <section data-step aria-labelledby="step-{j}" class="mx-auto max-w-[62rem] px-8 pt-6 pb-12 max-[900px]:px-3" style:min-height={j === steps.length - 1 ? high + 'px' : undefined}>
          <Step {step} k={j} of={steps.length} tight={width < 760} bind:grown />
        </section>
      {/each}
    </div>
  </div>
</main>
