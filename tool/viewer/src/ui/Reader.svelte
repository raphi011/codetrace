<script lang="ts">
  import { onMount } from 'svelte';
  import { Virtualizer, type VirtualizerHandle } from 'virtua/svelte';
  import { enlarge } from '../lib/enlarge.svelte';
  import { nav } from '../lib/history.svelte';
  import { viewer, type Place, type Reader } from '../lib/viewer.svelte';
  import Crumbs from './Crumbs.svelte';
  import Row from './Row.svelte';

  // The main call as one text. Only the rows on screen exist.
  let box: HTMLDivElement, list = $state<VirtualizerHandle>();
  // A deep trace gets narrow rails, the same for every row, so the code keeps its place.
  const rail = $derived(Math.max(4, Math.min(viewer.small ? 6 : 12, (viewer.small ? 60 : 170) / (viewer.M!.maxDepth + 1))));

  // The current call follows the text, but only while the reader scrolls: a jump picks it itself.
  let mine = false;
  // The ring shows only after Tab, as the focus also comes here by itself.
  let tab = false, ring = $state(false);
  // Another width breaks lines elsewhere, so what is at the top is remembered, and put back once the rows have their new heights.
  let first: Place = [], wide = 0, settle: ReturnType<typeof setTimeout> | undefined;
  const hold = () => {
    if (!list || settle || box.clientWidth !== wide) return;
    const y = list.getScrollOffset(), k = list.findItemIndex(y); first = y > 0 && viewer.rows[k] ? [[viewer.rows[k].key, top(k) - y]] : [];
  };
  const follow = () => {
    hold();
    if (!mine || !list) return;
    const r = viewer.rows[list.findItemIndex(list.getScrollOffset() + 100)];
    if (r && r.i >= 0 && r.i !== viewer.act) viewer.act = r.i;
  };
  const keys = new Set(['ArrowDown', 'ArrowUp', 'PageDown', 'PageUp', 'Home', 'End', ' ']);

  const top = (k: number) => list!.getItemOffset(k);
  const find = (key: string) => viewer.rows.findIndex((r) => r.key === key);
  onMount(() => {
    const me: Reader = {
      jump(key, near) {
        const k = find(key); if (k < 0 || !list) return;
        mine = false; if (box.contains(document.activeElement)) me.focus!(); // the pressed button may scroll away
        const calm = matchMedia('(prefers-reduced-motion: reduce)').matches, offset = key.endsWith(':head') ? -6 : -90, smooth = near && !calm && Math.abs(top(k) + offset - list.getScrollOffset()) < 1600;
        list.scrollToIndex(k, { align: 'start', offset, smooth });
        if (!smooth && !calm) box.animate([{ opacity: 0.2 }, { opacity: 1 }], { duration: 220, easing: 'ease-out' });
      },
      place(i) {
        if (!list) return [];
        const y = list.getScrollOffset(), rows = viewer.rows, was = i === undefined ? -1 : find(i + ':head'), seen: Place = [];
        // The row itself may go away, so remember those above it, too.
        for (let k = was >= 0 && top(was) >= y ? was : list.findItemIndex(y); k >= 0; k--) if (rows[k]) seen.push([rows[k].key, top(k) - y]);
        return seen;
      },
      restore(p) {
        const now = new Map(viewer.rows.map((r, k) => [r.key, k]));
        for (const [j, [key, y]] of p.entries()) {
          const k = now.get(key); if (k === undefined) continue;
          // What was between it and the screen is gone, so it comes to the top itself.
          mine = false; list?.scrollToIndex(k, { align: 'start', offset: j && y < -200 ? -6 : -y }); return;
        }
      },
      focus(i) {
        const to = i === undefined ? null : box.querySelector<HTMLElement>(`[data-head="${i}"],[data-hid~="${i}"]`);
        if (to) to.focus({ preventScroll: true }); else box.focus({ preventScroll: true });
      },
    };
    wide = box.clientWidth;
    const sizes = new ResizeObserver(() => {
      if (box.clientWidth === wide) return;
      wide = box.clientWidth; clearTimeout(settle);
      const put = () => { if (first.length) me.restore(first); };
      requestAnimationFrame(put); settle = setTimeout(() => { put(); settle = undefined; }, 150);
    });
    sizes.observe(box);
    viewer.reader = me; me.focus!();
    const kept = nav.keep('read', { save: () => me.place().slice(0, 40), restore: (p: Place) => me.restore(p) });
    return () => { kept(); sizes.disconnect(); clearTimeout(settle); if (viewer.reader === me) viewer.reader = null; };
  });
</script>

<svelte:window onpointerdown={() => (tab = false)} onkeydown={(e) => { tab = e.key === 'Tab'; if (!keys.has(e.key)) return; mine = true; if (document.activeElement === document.body && !viewer.palette) viewer.reader?.focus?.(); }} />

<main class="relative flex min-w-0 flex-1 flex-col" {@attach enlarge.pane({ name: 'The code that ran', shows: ['at'], inner: true })}>
  <Crumbs />
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <!-- No padding here: the list takes the box without it for the screen, and scrolling up would leave that much empty at the bottom. The last row brings the space. -->
  <div bind:this={box} tabindex="0" role="region" aria-label="The code that ran" class="relative min-h-0 flex-1 overflow-y-auto outline-none [overflow-anchor:none]"
    onkeydown={(e) => { if (e.key !== 'End' || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return; e.preventDefault(); list?.scrollToIndex(viewer.rows.length - 1, { align: 'end' }); /* the browser would go to where the end was guessed to be */ }}
    onfocus={() => (ring = tab)} onblur={() => (ring = false)} onwheel={() => (mine = true)} ontouchmove={() => (mine = true)} onpointerdown={(e) => { if (e.target === e.currentTarget) mine = true; }}>
    <Virtualizer bind:this={list} data={viewer.rows} getKey={(r) => r.key} bufferSize={500} onscroll={follow}>
      {#snippet children(row)}<Row {row} {rail} />{#if row === viewer.rows.at(-1)}<div class="h-40" aria-hidden="true"></div>{/if}{/snippet}
    </Virtualizer>
  </div>
  {#if ring}<div class="pointer-events-none absolute inset-x-0 top-10 bottom-0 z-10 inset-ring-2 inset-ring-accent" aria-hidden="true"></div>{/if}
</main>
